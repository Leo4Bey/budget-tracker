package handlers

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"butce-takip/internal/middleware"
)

type CategoryLimitRequest struct {
	Category     string  `json:"category"`
	MonthlyLimit float64 `json:"monthly_limit"`
}

type CategoryLimitItem struct {
	ID           int     `json:"id"`
	Category     string  `json:"category"`
	MonthlyLimit float64 `json:"monthly_limit"`
	Spent        float64 `json:"spent"`
	Percentage   float64 `json:"percentage"`
	Status       string  `json:"status"` // NORMAL, WARNING (>=80%), EXCEEDED (>=100%)
}

// POST /api/limits — Kategori limiti ekle veya mevcutsa güncelle (Upsert)
func (a *App) SetCategoryLimitHandler(w http.ResponseWriter, r *http.Request) {
	authUserID, ok := r.Context().Value(middleware.UserIDKey).(int)
	if !ok || authUserID == 0 {
		http.Error(w, "Kullanıcı kimliği doğrulanamadı", http.StatusUnauthorized)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	var req CategoryLimitRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Geçersiz JSON formatı", http.StatusBadRequest)
		return
	}

	req.Category = strings.TrimSpace(req.Category)
	if hasControlChars(req.Category) || !isValidLength(req.Category, 2, 50) {
		http.Error(w, "Kategori adı 2 ile 50 karakter arasında olmalı ve kontrol karakteri içermemelidir", http.StatusBadRequest)
		return
	}
	limitVal, validLimit := sanitizeAmount(req.MonthlyLimit)
	if !validLimit {
		http.Error(w, "Aylık limit 0'dan büyük ve en fazla 999.999.999,99 TL olmalıdır", http.StatusBadRequest)
		return
	}
	req.MonthlyLimit = limitVal

	query := `
		INSERT INTO category_limits (user_id, category, monthly_limit)
		VALUES ($1, $2, $3)
		ON CONFLICT (user_id, category)
		DO UPDATE SET monthly_limit = EXCLUDED.monthly_limit
		RETURNING id`

	var limitID int
	if err := a.DB.QueryRowContext(r.Context(), query, authUserID, req.Category, req.MonthlyLimit).Scan(&limitID); err != nil {
		log.Printf("❌ Kategori limiti kaydedilemedi (user_id=%d): %v", authUserID, err)
		http.Error(w, "Limit kaydedilemedi. Lütfen daha sonra tekrar deneyin.", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]any{
		"status":        "success",
		"limit_id":      limitID,
		"category":      req.Category,
		"monthly_limit": req.MonthlyLimit,
		"message":       "Kategori limiti başarıyla kaydedildi.",
	})
}

// GET /api/limits?month=2026-12 (month opsiyonel, boşsa içinde bulunulan ay)
func (a *App) GetCategoryLimitsHandler(w http.ResponseWriter, r *http.Request) {
	authUserID, ok := r.Context().Value(middleware.UserIDKey).(int)
	if !ok || authUserID == 0 {
		http.Error(w, "Kullanıcı kimliği doğrulanamadı", http.StatusUnauthorized)
		return
	}

	monthParam := strings.TrimSpace(r.URL.Query().Get("month"))
	var startTime, endTime time.Time
	var err error

	if monthParam != "" {
		startTime, endTime, err = parseMonthRange(monthParam)
		if err != nil {
			http.Error(w, "Geçersiz ay formatı (YYYY-MM olmalı)", http.StatusBadRequest)
			return
		}
	} else {
		now := nowInAppTZ()
		startTime = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		endTime = startTime.AddDate(0, 1, 0)
	}

	query := `
		SELECT
			cl.id,
			cl.category,
			cl.monthly_limit,
			COALESCE(SUM(t.amount), 0) AS spent
		FROM category_limits cl
		LEFT JOIN transactions t
			ON t.user_id = cl.user_id
			AND LOWER(t.category) = LOWER(cl.category)
			AND t.type = 'EXPENSE'
			AND t.created_at >= $2 AND t.created_at < $3
		WHERE cl.user_id = $1
		GROUP BY cl.id, cl.category, cl.monthly_limit
		ORDER BY cl.category ASC`

	rows, err := a.DB.QueryContext(r.Context(), query, authUserID, startTime, endTime)
	if err != nil {
		log.Printf("❌ Limitler listelenemedi (user_id=%d): %v", authUserID, err)
		http.Error(w, "Limitler listelenemedi. Lütfen daha sonra tekrar deneyin.", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	items := make([]map[string]any, 0)
	for rows.Next() {
		var id int
		var category string
		var monthlyLimit, spent float64
		if err := rows.Scan(&id, &category, &monthlyLimit, &spent); err != nil {
			log.Printf("❌ Limit satırı okunamadı (user_id=%d): %v", authUserID, err)
			http.Error(w, "Limitler okunurken hata oluştu.", http.StatusInternalServerError)
			return
		}

		pct := 0.0
		if monthlyLimit > 0 {
			pct = (spent / monthlyLimit) * 100
		}

		status := "NORMAL"
		if pct >= 100 {
			status = "EXCEEDED"
		} else if pct >= 80 {
			status = "WARNING"
		}

		items = append(items, map[string]any{
			"id":            id,
			"category":      category,
			"monthly_limit": monthlyLimit,
			"spent":         spent,
			"percentage":    pct,
			"status":        status,
		})
	}
	if err := rows.Err(); err != nil {
		log.Printf("❌ Limit döngü hatası (user_id=%d): %v", authUserID, err)
		http.Error(w, "Limitler okunurken hata oluştu.", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"status": "success",
		"count":  len(items),
		"limits": items,
	})
}

// DELETE /api/limits/{id} — Kategori limitini sil
func (a *App) DeleteCategoryLimitHandler(w http.ResponseWriter, r *http.Request) {
	authUserID, ok := r.Context().Value(middleware.UserIDKey).(int)
	if !ok || authUserID == 0 {
		http.Error(w, "Kullanıcı kimliği doğrulanamadı", http.StatusUnauthorized)
		return
	}

	limitID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || limitID <= 0 {
		http.Error(w, "Geçersiz limit ID", http.StatusBadRequest)
		return
	}

	res, err := a.DB.ExecContext(r.Context(), `DELETE FROM category_limits WHERE id = $1 AND user_id = $2`, limitID, authUserID)
	if err != nil {
		log.Printf("❌ Limit silinemedi (user_id=%d, limit_id=%d): %v", authUserID, limitID, err)
		http.Error(w, "Limit silinemedi. Lütfen daha sonra tekrar deneyin.", http.StatusInternalServerError)
		return
	}

	affected, _ := res.RowsAffected()
	if affected == 0 {
		http.Error(w, "Limit bulunamadı", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"status":  "success",
		"message": "Kategori limiti silindi.",
	})
}
