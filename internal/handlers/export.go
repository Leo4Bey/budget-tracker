package handlers

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"butce-takip/internal/middleware"

	"github.com/xuri/excelize/v2"
)

func getMonthlyExportLimit(accountType string) int {
	if strings.ToUpper(strings.TrimSpace(accountType)) == "CORPORATE" {
		return 10
	}
	return 3
}

// GET /api/transactions/export-quota
func (a *App) GetExportQuotaHandler(w http.ResponseWriter, r *http.Request) {
	authUserID, ok := r.Context().Value(middleware.UserIDKey).(int)
	if !ok || authUserID == 0 {
		http.Error(w, "Kullanıcı kimliği doğrulanamadı", http.StatusUnauthorized)
		return
	}

	ctx := r.Context()
	var accountType string
	if err := a.DB.QueryRowContext(ctx, `SELECT account_type FROM users WHERE id = $1`, authUserID).Scan(&accountType); err != nil {
		log.Printf("❌ Kota için kullanıcı bilgisi alınamadı (user_id=%d): %v", authUserID, err)
		http.Error(w, "Kullanıcı bilgisi alınamadı", http.StatusInternalServerError)
		return
	}

	currentMonth := nowInAppTZ().Format("2006-01")
	var used int
	if err := a.DB.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM excel_exports WHERE user_id = $1 AND export_month = $2`,
		authUserID, currentMonth,
	).Scan(&used); err != nil {
		log.Printf("❌ Excel kota sayısı okunamadı (user_id=%d): %v", authUserID, err)
		http.Error(w, "Kota bilgisi alınamadı", http.StatusInternalServerError)
		return
	}

	limit := getMonthlyExportLimit(accountType)
	remaining := limit - used
	if remaining < 0 {
		remaining = 0
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"status":    "success",
		"used":      used,
		"limit":     limit,
		"remaining": remaining,
	})
}

// GET /api/transactions/export?month=2026-12
func (a *App) ExportTransactionsExcelHandler(w http.ResponseWriter, r *http.Request) {
	authUserID, ok := r.Context().Value(middleware.UserIDKey).(int)
	if !ok || authUserID == 0 {
		http.Error(w, "Kullanıcı kimliği doğrulanamadı", http.StatusUnauthorized)
		return
	}

	monthParam := strings.TrimSpace(r.URL.Query().Get("month"))
	if monthParam == "" {
		monthParam = nowInAppTZ().Format("2006-01")
	}
	startTime, endTime, err := parseMonthRange(monthParam)
	if err != nil {
		http.Error(w, "Geçersiz ay formatı (YYYY-MM olmalı)", http.StatusBadRequest)
		return
	}

	ctx := r.Context()
	quotaMonth := nowInAppTZ().Format("2006-01")

	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		log.Printf("❌ Excel export transaction başlatılamadı (user_id=%d): %v", authUserID, err)
		http.Error(w, "İşlem başlatılamadı", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	// Aynı kullanıcı ve ay için paralel istekleri sıraya koyarak kota yarışını kapatır
	lockKey := fmt.Sprintf("excel_export:%d:%s", authUserID, quotaMonth)
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, lockKey); err != nil {
		log.Printf("❌ Excel export kilidi alınamadı (user_id=%d): %v", authUserID, err)
		http.Error(w, "Kota kontrolü yapılamadı", http.StatusInternalServerError)
		return
	}

	var accountType string
	err = tx.QueryRowContext(ctx, `SELECT account_type FROM users WHERE id = $1`, authUserID).Scan(&accountType)
	if err == sql.ErrNoRows {
		http.Error(w, "Kullanıcı bulunamadı", http.StatusNotFound)
		return
	} else if err != nil {
		log.Printf("❌ Excel export hesap bilgisi okunamadı (user_id=%d): %v", authUserID, err)
		http.Error(w, "Hesap bilgisi okunamadı", http.StatusInternalServerError)
		return
	}

	maxLimit := getMonthlyExportLimit(accountType)

	var usedCount int
	err = tx.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM excel_exports WHERE user_id = $1 AND export_month = $2`,
		authUserID, quotaMonth,
	).Scan(&usedCount)
	if err != nil {
		log.Printf("❌ Excel kota kontrolü hatası (user_id=%d): %v", authUserID, err)
		http.Error(w, "Kota kontrolü yapılamadı", http.StatusInternalServerError)
		return
	}

	if usedCount >= maxLimit {
		http.Error(w, fmt.Sprintf("Bu ayki Excel indirme limitinize ulaştınız (%d/%d).", usedCount, maxLimit), http.StatusTooManyRequests)
		return
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT id, title, amount, type, category, created_at
		FROM transactions
		WHERE user_id = $1 AND created_at >= $2 AND created_at < $3
		ORDER BY created_at ASC, id ASC`,
		authUserID, startTime, endTime,
	)
	if err != nil {
		log.Printf("❌ Excel işlemleri alınamadı (user_id=%d): %v", authUserID, err)
		http.Error(w, "İşlemler alınamadı. Lütfen daha sonra tekrar deneyin.", http.StatusInternalServerError)
		return
	}

	type exportRow struct {
		ID        int
		Title     string
		Amount    float64
		Type      string
		Category  string
		CreatedAt time.Time
	}

	var exportRows []exportRow
	for rows.Next() {
		var row exportRow
		if err := rows.Scan(&row.ID, &row.Title, &row.Amount, &row.Type, &row.Category, &row.CreatedAt); err != nil {
			rows.Close()
			log.Printf("❌ Excel işlem satırı okunamadı (user_id=%d): %v", authUserID, err)
			http.Error(w, "İşlemler okunurken hata oluştu.", http.StatusInternalServerError)
			return
		}
		exportRows = append(exportRows, row)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		log.Printf("❌ Excel işlem döngü hatası (user_id=%d): %v", authUserID, err)
		http.Error(w, "İşlemler okunurken hata oluştu.", http.StatusInternalServerError)
		return
	}
	rows.Close()

	f := excelize.NewFile()
	defer f.Close()

	sheet := "Gelir-Gider"
	f.SetSheetName("Sheet1", sheet)

	headers := []string{"İşlem No", "Tarih", "Tür", "Kategori", "Açıklama", "Tutar (TL)"}
	headerStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#0F766E"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
	})

	for idx, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(idx+1, 1)
		f.SetCellValue(sheet, cell, h)
		f.SetCellStyle(sheet, cell, cell, headerStyle)
	}

	loc := appLocation()
	rowNum := 2
	var totalIncome, totalExpense float64

	for _, row := range exportRows {
		typeLabel := "Gider"
		signedAmount := -row.Amount
		if row.Type == "INCOME" {
			typeLabel = "Gelir"
			signedAmount = row.Amount
			totalIncome += row.Amount
		} else {
			totalExpense += row.Amount
		}

		f.SetCellValue(sheet, fmt.Sprintf("A%d", rowNum), row.ID)
		f.SetCellValue(sheet, fmt.Sprintf("B%d", rowNum), row.CreatedAt.In(loc).Format("02.01.2006 15:04"))
		f.SetCellValue(sheet, fmt.Sprintf("C%d", rowNum), typeLabel)
		f.SetCellValue(sheet, fmt.Sprintf("D%d", rowNum), row.Category)
		f.SetCellValue(sheet, fmt.Sprintf("E%d", rowNum), row.Title)
		f.SetCellValue(sheet, fmt.Sprintf("F%d", rowNum), signedAmount)
		rowNum++
	}

	rowNum++
	boldStyle, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	f.SetCellValue(sheet, fmt.Sprintf("E%d", rowNum), "Toplam Gelir:")
	f.SetCellValue(sheet, fmt.Sprintf("F%d", rowNum), totalIncome)
	f.SetCellStyle(sheet, fmt.Sprintf("E%d", rowNum), fmt.Sprintf("F%d", rowNum), boldStyle)

	rowNum++
	f.SetCellValue(sheet, fmt.Sprintf("E%d", rowNum), "Toplam Gider:")
	f.SetCellValue(sheet, fmt.Sprintf("F%d", rowNum), -totalExpense)
	f.SetCellStyle(sheet, fmt.Sprintf("E%d", rowNum), fmt.Sprintf("F%d", rowNum), boldStyle)

	rowNum++
	f.SetCellValue(sheet, fmt.Sprintf("E%d", rowNum), "Net Bakiye:")
	f.SetCellValue(sheet, fmt.Sprintf("F%d", rowNum), totalIncome-totalExpense)
	f.SetCellStyle(sheet, fmt.Sprintf("E%d", rowNum), fmt.Sprintf("F%d", rowNum), boldStyle)

	f.SetColWidth(sheet, "A", "A", 12)
	f.SetColWidth(sheet, "B", "B", 18)
	f.SetColWidth(sheet, "C", "C", 12)
	f.SetColWidth(sheet, "D", "D", 18)
	f.SetColWidth(sheet, "E", "E", 34)
	f.SetColWidth(sheet, "F", "F", 16)

	buf, err := f.WriteToBuffer()
	if err != nil {
		log.Printf("❌ Excel tamponu yazılamadı (user_id=%d): %v", authUserID, err)
		http.Error(w, "Excel dosyası oluşturulamadı", http.StatusInternalServerError)
		return
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO excel_exports (user_id, export_month) VALUES ($1, $2)`,
		authUserID, quotaMonth,
	); err != nil {
		log.Printf("❌ Excel kota kaydı yazılamadı (user_id=%d): %v", authUserID, err)
		http.Error(w, "Kota kaydı güncellenemedi", http.StatusInternalServerError)
		return
	}

	if err := tx.Commit(); err != nil {
		log.Printf("❌ Excel export commit hatası (user_id=%d): %v", authUserID, err)
		http.Error(w, "Excel dışa aktarma onaylanamadı", http.StatusInternalServerError)
		return
	}

	fileName := fmt.Sprintf("BiButce_%s.xlsx", monthParam)
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fileName))
	w.Write(buf.Bytes())
}
