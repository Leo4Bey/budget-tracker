package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"butce-takip/internal/middleware"
	"butce-takip/internal/models"

	amqp "github.com/rabbitmq/amqp091-go"
)

type RecurringExpenseRequest struct {
	Title    string  `json:"title"`
	Vendor   string  `json:"vendor"`
	Amount   float64 `json:"amount"`
	Type     string  `json:"type"`
	Category string  `json:"category"`
	DueDay   int     `json:"due_day"`
}

type RecurringExpenseItem struct {
	ID       int     `json:"id"`
	Title    string  `json:"title"`
	Vendor   string  `json:"vendor"`
	Amount   float64 `json:"amount"`
	Type     string  `json:"type"`
	Category string  `json:"category"`
	DueDay   int     `json:"due_day"`
}

// POST /api/recurring — Yeni düzenli gelir veya gider ekle
func (a *App) CreateRecurringExpenseHandler(w http.ResponseWriter, r *http.Request) {
	authUserID, ok := r.Context().Value(middleware.UserIDKey).(int)
	if !ok || authUserID == 0 {
		http.Error(w, "Kullanıcı kimliği doğrulanamadı", http.StatusUnauthorized)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	var req RecurringExpenseRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Geçersiz JSON formatı", http.StatusBadRequest)
		return
	}

	req.Title = strings.TrimSpace(req.Title)
	req.Vendor = strings.TrimSpace(req.Vendor)
	req.Category = strings.TrimSpace(req.Category)
	req.Type = strings.ToUpper(strings.TrimSpace(req.Type))

	if req.Type == "" {
		req.Type = "EXPENSE"
	}
	if req.Type != "INCOME" && req.Type != "EXPENSE" {
		http.Error(w, "Tür yalnızca INCOME veya EXPENSE olabilir", http.StatusBadRequest)
		return
	}
	if hasControlChars(req.Title) || !isValidLength(req.Title, 2, 120) {
		http.Error(w, "Başlık 2 ile 120 karakter arasında olmalı ve kontrol karakteri içermemelidir", http.StatusBadRequest)
		return
	}
	if req.Vendor != "" && (hasControlChars(req.Vendor) || !isValidLength(req.Vendor, 2, 100)) {
		http.Error(w, "Kurum/sağlayıcı adı 2 ile 100 karakter arasında olmalıdır", http.StatusBadRequest)
		return
	}
	amount, validAmount := sanitizeAmount(req.Amount)
	if !validAmount {
		http.Error(w, "Tutar 0'dan büyük ve en fazla 999.999.999,99 TL olmalıdır", http.StatusBadRequest)
		return
	}
	req.Amount = amount

	if req.Category == "" {
		req.Category = "Genel"
	} else if hasControlChars(req.Category) || !isValidLength(req.Category, 2, 50) {
		http.Error(w, "Kategori 2 ile 50 karakter arasında olmalıdır", http.StatusBadRequest)
		return
	}
	if req.DueDay < 1 || req.DueDay > 31 {
		http.Error(w, "Ödeme günü 1 ile 31 arasında olmalıdır", http.StatusBadRequest)
		return
	}

	query := `
		INSERT INTO recurring_expenses (user_id, title, vendor, amount, type, category, due_day)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id`

	var newID int
	err := a.DB.QueryRowContext(
		r.Context(), query,
		authUserID, req.Title, req.Vendor, req.Amount, req.Type, req.Category, req.DueDay,
	).Scan(&newID)
	if err != nil {
		log.Printf("❌ Düzenli kayıt eklenemedi (user_id=%d): %v", authUserID, err)
		http.Error(w, "Düzenli kayıt eklenemedi. Lütfen daha sonra tekrar deneyin.", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]any{
		"status":       "success",
		"recurring_id": newID,
		"message":      "Düzenli kayıt başarıyla eklendi.",
	})
}

// GET /api/recurring — Önce günü gelenleri otomatik işle, sonra listele
func (a *App) ListRecurringExpensesHandler(w http.ResponseWriter, r *http.Request) {
	authUserID, ok := r.Context().Value(middleware.UserIDKey).(int)
	if !ok || authUserID == 0 {
		http.Error(w, "Kullanıcı kimliği doğrulanamadı", http.StatusUnauthorized)
		return
	}

	ctx := r.Context()
	appliedCount := a.syncDueRecurring(ctx, authUserID)

	query := `
		SELECT id, title, COALESCE(vendor, ''), amount, type, category, due_day
		FROM recurring_expenses
		WHERE user_id = $1
		ORDER BY due_day ASC, id ASC`

	rows, err := a.DB.QueryContext(ctx, query, authUserID)
	if err != nil {
		log.Printf("❌ Düzenli kayıtlar listelenemedi (user_id=%d): %v", authUserID, err)
		http.Error(w, "Düzenli kayıtlar listelenemedi. Lütfen daha sonra tekrar deneyin.", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	items := make([]RecurringExpenseItem, 0)
	for rows.Next() {
		var item RecurringExpenseItem
		if err := rows.Scan(&item.ID, &item.Title, &item.Vendor, &item.Amount, &item.Type, &item.Category, &item.DueDay); err != nil {
			log.Printf("❌ Düzenli kayıt satırı okunamadı (user_id=%d): %v", authUserID, err)
			http.Error(w, "Düzenli kayıtlar okunurken hata oluştu.", http.StatusInternalServerError)
			return
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		log.Printf("❌ Düzenli kayıt döngü hatası (user_id=%d): %v", authUserID, err)
		http.Error(w, "Düzenli kayıtlar okunurken hata oluştu.", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"status":       "success",
		"count":        len(items),
		"auto_applied": appliedCount,
		"recurring":    items,
	})
}

type dueRecurringItem struct {
	Title    string
	Amount   float64
	Type     string
	Category string
}

func (a *App) syncDueRecurring(ctx context.Context, userID int) int {
	now := nowInAppTZ()
	currentMonth := now.Format("2006-01")
	lastDayOfMonth := time.Date(now.Year(), now.Month()+1, 0, 0, 0, 0, 0, now.Location()).Day()
	today := now.Day()

	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		log.Printf("❌ Düzenli kayıt transaction başlatılamadı (user_id=%d): %v", userID, err)
		return 0
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, `
		UPDATE recurring_expenses
		SET last_applied_month = $2
		WHERE user_id = $1
		  AND COALESCE(last_applied_month, '') <> $2
		  AND LEAST(due_day, $3) <= $4
		RETURNING title, amount, type, category`,
		userID, currentMonth, lastDayOfMonth, today,
	)
	if err != nil {
		log.Printf("❌ Düzenli kayıt güncelleme hatası (user_id=%d): %v", userID, err)
		return 0
	}

	var dueItems []dueRecurringItem
	for rows.Next() {
		var item dueRecurringItem
		if err := rows.Scan(&item.Title, &item.Amount, &item.Type, &item.Category); err != nil {
			rows.Close()
			log.Printf("❌ Düzenli kayıt okuma hatası (user_id=%d): %v", userID, err)
			return 0
		}
		dueItems = append(dueItems, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		log.Printf("❌ Düzenli kayıt satır hatası (user_id=%d): %v", userID, err)
		return 0
	}
	rows.Close()

	if len(dueItems) == 0 {
		return 0
	}

	for _, item := range dueItems {
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO transactions (user_id, title, amount, type, category) VALUES ($1, $2, $3, $4, $5)`,
			userID, item.Title+" (Otomatik)", item.Amount, item.Type, item.Category,
		)
		if err != nil {
			log.Printf("❌ Otomatik işlem eklenemedi, geri alınıyor (user_id=%d): %v", userID, err)
			return 0
		}
	}

	if err := tx.Commit(); err != nil {
		log.Printf("❌ Düzenli kayıt commit hatası (user_id=%d): %v", userID, err)
		return 0
	}

	if a.RabbitChan != nil {
		for _, item := range dueItems {
			if item.Type != "EXPENSE" {
				continue
			}
			req := models.TransactionRequest{
				UserID:   userID,
				Title:    item.Title + " (Otomatik)",
				Amount:   item.Amount,
				Type:     item.Type,
				Category: item.Category,
			}
			eventData, _ := json.Marshal(req)
			_ = a.RabbitChan.PublishWithContext(ctx, "", "budget_alerts", false, false, amqp.Publishing{
				ContentType: "application/json",
				Body:        eventData,
			})
		}
	}

	if a.RedisClient != nil {
		a.RedisClient.Del(
			ctx,
			fmt.Sprintf("summary:%d:all", userID),
			fmt.Sprintf("summary:%d:%s", userID, currentMonth),
		)
	}

	return len(dueItems)
}

// DELETE /api/recurring/{id} — Düzenli kaydı sil
func (a *App) DeleteRecurringExpenseHandler(w http.ResponseWriter, r *http.Request) {
	authUserID, ok := r.Context().Value(middleware.UserIDKey).(int)
	if !ok || authUserID == 0 {
		http.Error(w, "Kullanıcı kimliği doğrulanamadı", http.StatusUnauthorized)
		return
	}

	recID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || recID <= 0 {
		http.Error(w, "Geçersiz kayıt ID", http.StatusBadRequest)
		return
	}

	res, err := a.DB.ExecContext(r.Context(), `DELETE FROM recurring_expenses WHERE id = $1 AND user_id = $2`, recID, authUserID)
	if err != nil {
		log.Printf("❌ Düzenli kayıt silinemedi (user_id=%d, rec_id=%d): %v", authUserID, recID, err)
		http.Error(w, "Düzenli kayıt silinemedi. Lütfen daha sonra tekrar deneyin.", http.StatusInternalServerError)
		return
	}

	affected, _ := res.RowsAffected()
	if affected == 0 {
		http.Error(w, "Düzenli kayıt bulunamadı", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"status":  "success",
		"message": "Düzenli kayıt silindi.",
	})
}
