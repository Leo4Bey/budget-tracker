package handlers

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"

	"butce-takip/internal/middleware"
)

const maxMoneyAmount = 999999999.99

var (
	appLocOnce sync.Once
	appLoc     *time.Location
)

func appLocation() *time.Location {
	appLocOnce.Do(func() {
		loc, err := time.LoadLocation("Europe/Istanbul")
		if err != nil {
			loc = time.FixedZone("TRT", 3*3600)
		}
		appLoc = loc
	})
	return appLoc
}

func nowInAppTZ() time.Time {
	return time.Now().In(appLocation())
}

func parseMonthRange(monthParam string) (time.Time, time.Time, error) {
	startTime, err := time.ParseInLocation("2006-01", monthParam, appLocation())
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	return startTime, startTime.AddDate(0, 1, 0), nil
}

func sanitizeAmount(val float64) (float64, bool) {
	if math.IsNaN(val) || math.IsInf(val, 0) || val <= 0 || val > maxMoneyAmount {
		return 0, false
	}
	rounded := math.Round(val*100) / 100
	if rounded <= 0 || rounded > maxMoneyAmount {
		return 0, false
	}
	return rounded, true
}

type TransactionItem struct {
	ID             int       `json:"id"`
	Title          string    `json:"title"`
	Amount         float64   `json:"amount"`
	Currency       string    `json:"currency"`
	OriginalAmount float64   `json:"original_amount"`
	ExchangeRate   float64   `json:"exchange_rate"`
	Type           string    `json:"type"`
	Category       string    `json:"category"`
	CreatedAt      time.Time `json:"created_at"`
}

// GET /api/profile
func (a *App) GetProfileHandler(w http.ResponseWriter, r *http.Request) {
	authUserID, ok := r.Context().Value(middleware.UserIDKey).(int)
	if !ok || authUserID == 0 {
		http.Error(w, "Kullanıcı kimliği doğrulanamadı", http.StatusUnauthorized)
		return
	}

	query := `
		SELECT 
			u.id, u.full_name, u.email, u.account_type,
			COALESCE(c.company_name, ''),
			COALESCE(c.tax_number, ''),
			COALESCE(c.tax_office, '')
		FROM users u
		LEFT JOIN company_profiles c ON c.user_id = u.id
		WHERE u.id = $1`

	var id int
	var fullName, email, accountType, companyName, taxNumber, taxOffice string
	err := a.DB.QueryRowContext(r.Context(), query, authUserID).Scan(
		&id, &fullName, &email, &accountType, &companyName, &taxNumber, &taxOffice,
	)
	if err == sql.ErrNoRows {
		http.Error(w, "Kullanıcı bulunamadı", http.StatusNotFound)
		return
	} else if err != nil {
		log.Printf("❌ Profil bilgisi alınamadı (user_id=%d): %v", authUserID, err)
		http.Error(w, "Profil bilgisi alınamadı. Lütfen daha sonra tekrar deneyin.", http.StatusInternalServerError)
		return
	}

	resp := map[string]any{
		"user_id":      id,
		"full_name":    fullName,
		"email":        email,
		"account_type": accountType,
	}

	if accountType == "CORPORATE" {
		resp["company"] = map[string]any{
			"company_name": companyName,
			"tax_number":   taxNumber,
			"tax_office":   taxOffice,
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// GET /api/transactions?month=2026-12 (month opsiyonel)
func (a *App) ListTransactionsHandler(w http.ResponseWriter, r *http.Request) {
	authUserID, ok := r.Context().Value(middleware.UserIDKey).(int)
	if !ok || authUserID == 0 {
		http.Error(w, "Kullanıcı kimliği doğrulanamadı", http.StatusUnauthorized)
		return
	}

	monthParam := strings.TrimSpace(r.URL.Query().Get("month"))
	ctx := r.Context()

	var rows *sql.Rows
	var err error

	if monthParam != "" {
		startTime, endTime, parseErr := parseMonthRange(monthParam)
		if parseErr != nil {
			http.Error(w, "Geçersiz ay formatı (YYYY-MM olmalı, örn: 2026-12)", http.StatusBadRequest)
			return
		}

		query := `
			SELECT id, title, amount,
			       COALESCE(currency, 'TRY'),
			       COALESCE(original_amount, amount),
			       COALESCE(exchange_rate, 1.0),
			       type, category, created_at
			FROM transactions
			WHERE user_id = $1 AND created_at >= $2 AND created_at < $3
			ORDER BY created_at DESC, id DESC
			LIMIT 100`
		rows, err = a.DB.QueryContext(ctx, query, authUserID, startTime, endTime)
	} else {
		query := `
			SELECT id, title, amount,
			       COALESCE(currency, 'TRY'),
			       COALESCE(original_amount, amount),
			       COALESCE(exchange_rate, 1.0),
			       type, category, created_at
			FROM transactions
			WHERE user_id = $1
			ORDER BY created_at DESC, id DESC
			LIMIT 100`
		rows, err = a.DB.QueryContext(ctx, query, authUserID)
	}

	if err != nil {
		log.Printf("❌ İşlemler listelenemedi (user_id=%d): %v", authUserID, err)
		http.Error(w, "İşlemler listelenemedi. Lütfen daha sonra tekrar deneyin.", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	items := make([]TransactionItem, 0)
	for rows.Next() {
		var item TransactionItem
		if err := rows.Scan(
			&item.ID, &item.Title, &item.Amount,
			&item.Currency, &item.OriginalAmount, &item.ExchangeRate,
			&item.Type, &item.Category, &item.CreatedAt,
		); err != nil {
			log.Printf("❌ İşlem satırı okunamadı (user_id=%d): %v", authUserID, err)
			http.Error(w, "İşlemler okunurken hata oluştu.", http.StatusInternalServerError)
			return
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		log.Printf("❌ İşlem listesi döngü hatası (user_id=%d): %v", authUserID, err)
		http.Error(w, "İşlemler okunurken hata oluştu.", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"status":       "success",
		"count":        len(items),
		"transactions": items,
	})
}

// DELETE /api/transactions/{id}
func (a *App) DeleteTransactionHandler(w http.ResponseWriter, r *http.Request) {
	authUserID, ok := r.Context().Value(middleware.UserIDKey).(int)
	if !ok || authUserID == 0 {
		http.Error(w, "Kullanıcı kimliği doğrulanamadı", http.StatusUnauthorized)
		return
	}

	txID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || txID <= 0 {
		http.Error(w, "Geçersiz işlem ID", http.StatusBadRequest)
		return
	}

	ctx := r.Context()
	var deletedAt time.Time
	err = a.DB.QueryRowContext(
		ctx,
		`DELETE FROM transactions WHERE id = $1 AND user_id = $2 RETURNING created_at`,
		txID, authUserID,
	).Scan(&deletedAt)
	if err == sql.ErrNoRows {
		http.Error(w, "İşlem bulunamadı", http.StatusNotFound)
		return
	} else if err != nil {
		log.Printf("❌ İşlem silinemedi (user_id=%d, tx_id=%d): %v", authUserID, txID, err)
		http.Error(w, "İşlem silinemedi. Lütfen daha sonra tekrar deneyin.", http.StatusInternalServerError)
		return
	}

	if a.RedisClient != nil {
		deletedMonth := deletedAt.In(appLocation()).Format("2006-01")
		currentMonth := nowInAppTZ().Format("2006-01")
		a.RedisClient.Del(
			ctx,
			fmt.Sprintf("summary:%d:all", authUserID),
			fmt.Sprintf("summary:%d:%s", authUserID, deletedMonth),
			fmt.Sprintf("summary:%d:%s", authUserID, currentMonth),
		)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"status":  "success",
		"message": "İşlem silindi.",
	})
}

// POST /api/logout
func (a *App) LogoutHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	sessionID, _ := ctx.Value(middleware.SessionIDKey).(string)
	if sessionID == "" {
		if cookie, err := r.Cookie("session_id"); err == nil {
			sessionID = strings.TrimSpace(cookie.Value)
		}
	}
	authUserID, _ := ctx.Value(middleware.UserIDKey).(int)

	if sessionID != "" && a.RedisClient != nil {
		pipe := a.RedisClient.Pipeline()
		pipe.Del(ctx, fmt.Sprintf("session:%s", sessionID))
		if authUserID > 0 {
			pipe.SRem(ctx, fmt.Sprintf("user_sessions:%d", authUserID), sessionID)
		}
		if _, err := pipe.Exec(ctx); err != nil {
			log.Printf("⚠️ Oturum kapatma Redis hatası (user_id=%d): %v", authUserID, err)
		}
	}

	http.SetCookie(w, &http.Cookie{
		Name:     "session_id",
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   isProductionEnv(),
		MaxAge:   -1,
		SameSite: http.SameSiteLaxMode,
	})

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"status":  "success",
		"message": "Oturum başarıyla kapatıldı.",
	})
}
