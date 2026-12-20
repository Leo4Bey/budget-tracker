package handlers

import (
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

func (a *App) CreateTransactionHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := r.Context().Value(middleware.UserIDKey).(int)
	if !ok || userID == 0 {
		http.Error(w, "Kullanıcı kimliği doğrulanamadı", http.StatusUnauthorized)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	var req models.TransactionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Geçersiz JSON formatı veya çok büyük istek gövdesi", http.StatusBadRequest)
		return
	}

	req.Title = strings.TrimSpace(req.Title)
	req.Category = strings.TrimSpace(req.Category)
	req.Type = strings.ToUpper(strings.TrimSpace(req.Type))

	if hasControlChars(req.Title) || !isValidLength(req.Title, 2, 120) {
		http.Error(w, "İşlem başlığı 2 ile 120 karakter arasında olmalı ve satır/kontrol karakteri içermemelidir", http.StatusBadRequest)
		return
	}
	amount, validAmount := sanitizeAmount(req.Amount)
	if !validAmount {
		http.Error(w, "Tutar 0'dan büyük ve en fazla 999.999.999,99 TL olmalıdır", http.StatusBadRequest)
		return
	}
	req.Amount = amount

	if req.Type != "INCOME" && req.Type != "EXPENSE" {
		http.Error(w, "İşlem türü yalnızca INCOME veya EXPENSE olabilir", http.StatusBadRequest)
		return
	}
	if req.Category == "" {
		req.Category = "Genel"
	} else if hasControlChars(req.Category) || !isValidLength(req.Category, 2, 50) {
		http.Error(w, "Kategori adı 2 ile 50 karakter arasında olmalı ve kontrol karakteri içermemelidir", http.StatusBadRequest)
		return
	}

	req.UserID = userID
	ctx := r.Context()

	query := `INSERT INTO transactions (user_id, title, amount, type, category) 
	          VALUES ($1, $2, $3, $4, $5) RETURNING id`
	var newID int
	err := a.DB.QueryRowContext(ctx, query, req.UserID, req.Title, req.Amount, req.Type, req.Category).Scan(&newID)
	if err != nil {
		log.Printf("❌ İşlem kaydedilemedi (user_id=%d): %v", req.UserID, err)
		http.Error(w, "İşlem kaydedilemedi. Lütfen daha sonra tekrar deneyin.", http.StatusInternalServerError)
		return
	}

	if a.RedisClient != nil {
		currentMonth := nowInAppTZ().Format("2006-01")
		a.RedisClient.Del(
			ctx,
			fmt.Sprintf("summary:%d:all", req.UserID),
			fmt.Sprintf("summary:%d:%s", req.UserID, currentMonth),
		)
	}

	if a.RabbitChan != nil {
		eventData, _ := json.Marshal(req)
		if err := a.RabbitChan.PublishWithContext(ctx, "", "budget_alerts", false, false, amqp.Publishing{
			ContentType: "application/json",
			Body:        eventData,
		}); err != nil {
			log.Printf("⚠️ RabbitMQ mesajı yayınlanamadı (user_id=%d): %v", req.UserID, err)
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]any{
		"status":         "success",
		"transaction_id": newID,
		"message":        "İşlem başarıyla kaydedildi.",
	})
}

func (a *App) GetBalanceSummaryHandler(w http.ResponseWriter, r *http.Request) {
	authUserID, ok := r.Context().Value(middleware.UserIDKey).(int)
	if !ok || authUserID == 0 {
		http.Error(w, "Kullanıcı kimliği doğrulanamadı", http.StatusUnauthorized)
		return
	}

	reqUserID, err := strconv.Atoi(r.PathValue("user_id"))
	if err != nil || reqUserID != authUserID {
		http.Error(w, "Yetkisiz erişim", http.StatusForbidden)
		return
	}

	ctx := r.Context()
	monthParam := strings.TrimSpace(r.URL.Query().Get("month"))
	cacheKey := fmt.Sprintf("summary:%d:all", authUserID)

	var startTime, endTime time.Time
	if monthParam != "" {
		startTime, endTime, err = parseMonthRange(monthParam)
		if err != nil {
			http.Error(w, "Geçersiz ay formatı (YYYY-MM olmalı, örn: 2026-12)", http.StatusBadRequest)
			return
		}
		cacheKey = fmt.Sprintf("summary:%d:%s", authUserID, monthParam)
	}

	// 1. Redis Önbellek Kontrolü
	if a.RedisClient != nil {
		if cached, err := a.RedisClient.Get(ctx, cacheKey).Result(); err == nil {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Cache", "HIT")
			w.Write([]byte(cached))
			return
		}
	}

	// 2. PostgreSQL Hesaplama
	var totalIncome, totalExpense float64
	if monthParam != "" {
		query := `
			SELECT
				COALESCE(SUM(CASE WHEN type = 'INCOME' THEN amount ELSE 0 END), 0),
				COALESCE(SUM(CASE WHEN type = 'EXPENSE' THEN amount ELSE 0 END), 0)
			FROM transactions
			WHERE user_id = $1 AND created_at >= $2 AND created_at < $3`
		err = a.DB.QueryRowContext(ctx, query, authUserID, startTime, endTime).Scan(&totalIncome, &totalExpense)
	} else {
		query := `
			SELECT
				COALESCE(SUM(CASE WHEN type = 'INCOME' THEN amount ELSE 0 END), 0),
				COALESCE(SUM(CASE WHEN type = 'EXPENSE' THEN amount ELSE 0 END), 0)
			FROM transactions
			WHERE user_id = $1`
		err = a.DB.QueryRowContext(ctx, query, authUserID).Scan(&totalIncome, &totalExpense)
	}

	if err != nil {
		log.Printf("❌ Bakiye özeti hesaplanamadı (user_id=%d): %v", authUserID, err)
		http.Error(w, "Özet hesaplanamadı. Lütfen daha sonra tekrar deneyin.", http.StatusInternalServerError)
		return
	}

	resp := map[string]any{
		"user_id":       authUserID,
		"month":         monthParam,
		"total_income":  totalIncome,
		"total_expense": totalExpense,
		"net_balance":   totalIncome - totalExpense,
	}

	jsonBytes, _ := json.Marshal(resp)

	// 3. Redis'e Yaz (5 dakika TTL)
	if a.RedisClient != nil {
		a.RedisClient.Set(ctx, cacheKey, jsonBytes, 5*time.Minute)
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Cache", "MISS")
	w.Write(jsonBytes)
}
