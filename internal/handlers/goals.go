package handlers

import (
	"database/sql"
	"encoding/json"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"butce-takip/internal/middleware"
)

type SavingsGoalItem struct {
	ID            int        `json:"id"`
	Title         string     `json:"title"`
	TargetAmount  float64    `json:"target_amount"`
	CurrentAmount float64    `json:"current_amount"`
	Percentage    float64    `json:"percentage"`
	Completed     bool       `json:"completed"`
	CompletedAt   *time.Time `json:"completed_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
}

func buildGoalItem(id int, title string, target, current float64, completedAt sql.NullTime, createdAt time.Time) SavingsGoalItem {
	pct := 0.0
	if target > 0 {
		pct = math.Round((current/target)*1000) / 10
		if pct > 100 {
			pct = 100
		}
	}
	item := SavingsGoalItem{
		ID:            id,
		Title:         title,
		TargetAmount:  target,
		CurrentAmount: current,
		Percentage:    pct,
		Completed:     completedAt.Valid || current >= target,
		CreatedAt:     createdAt,
	}
	if completedAt.Valid {
		t := completedAt.Time
		item.CompletedAt = &t
	}
	return item
}

// GET /api/goals
func (a *App) ListGoalsHandler(w http.ResponseWriter, r *http.Request) {
	authUserID, ok := r.Context().Value(middleware.UserIDKey).(int)
	if !ok || authUserID == 0 {
		http.Error(w, "Kullanıcı kimliği doğrulanamadı", http.StatusUnauthorized)
		return
	}

	rows, err := a.DB.QueryContext(r.Context(), `
		SELECT id, title, target_amount, current_amount, completed_at, created_at
		FROM savings_goals
		WHERE user_id = $1
		ORDER BY (completed_at IS NOT NULL) ASC, created_at DESC, id DESC`,
		authUserID,
	)
	if err != nil {
		log.Printf("❌ Tasarruf hedefleri listelenemedi (user_id=%d): %v", authUserID, err)
		http.Error(w, "Tasarruf hedefleri alınamadı.", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	goals := make([]SavingsGoalItem, 0)
	for rows.Next() {
		var id int
		var title string
		var target, current float64
		var completedAt sql.NullTime
		var createdAt time.Time
		if err := rows.Scan(&id, &title, &target, &current, &completedAt, &createdAt); err != nil {
			log.Printf("❌ Tasarruf hedefi okunamadı (user_id=%d): %v", authUserID, err)
			http.Error(w, "Tasarruf hedefleri okunamadı.", http.StatusInternalServerError)
			return
		}
		goals = append(goals, buildGoalItem(id, title, target, current, completedAt, createdAt))
	}
	if err := rows.Err(); err != nil {
		log.Printf("❌ Tasarruf hedefi döngü hatası (user_id=%d): %v", authUserID, err)
		http.Error(w, "Tasarruf hedefleri okunamadı.", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"status": "success",
		"goals":  goals,
	})
}

// POST /api/goals
func (a *App) CreateGoalHandler(w http.ResponseWriter, r *http.Request) {
	authUserID, ok := r.Context().Value(middleware.UserIDKey).(int)
	if !ok || authUserID == 0 {
		http.Error(w, "Kullanıcı kimliği doğrulanamadı", http.StatusUnauthorized)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	var req struct {
		Title         string  `json:"title"`
		TargetAmount  float64 `json:"target_amount"`
		CurrentAmount float64 `json:"current_amount"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Geçersiz JSON formatı", http.StatusBadRequest)
		return
	}

	req.Title = strings.TrimSpace(req.Title)
	if hasControlChars(req.Title) || !isValidLength(req.Title, 2, 120) {
		http.Error(w, "Hedef adı 2 ile 120 karakter arasında olmalıdır", http.StatusBadRequest)
		return
	}

	target, validTarget := sanitizeAmount(req.TargetAmount)
	if !validTarget {
		http.Error(w, "Hedef tutar 0'dan büyük ve geçerli bir sayı olmalıdır", http.StatusBadRequest)
		return
	}

	current := 0.0
	if req.CurrentAmount != 0 {
		if math.IsNaN(req.CurrentAmount) || math.IsInf(req.CurrentAmount, 0) || req.CurrentAmount < 0 || req.CurrentAmount > maxMoneyAmount {
			http.Error(w, "Başlangıç tutarı negatif veya aşırı büyük olamaz", http.StatusBadRequest)
			return
		}
		current = math.Round(req.CurrentAmount*100) / 100
	}

	ctx := r.Context()
	var completedAtParam any
	if current >= target {
		completedAtParam = time.Now()
	}

	var id int
	var completedAt sql.NullTime
	var createdAt time.Time
	err := a.DB.QueryRowContext(ctx, `
		INSERT INTO savings_goals (user_id, title, target_amount, current_amount, completed_at)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, completed_at, created_at`,
		authUserID, req.Title, target, current, completedAtParam,
	).Scan(&id, &completedAt, &createdAt)
	if err != nil {
		log.Printf("❌ Tasarruf hedefi oluşturulamadı (user_id=%d): %v", authUserID, err)
		http.Error(w, "Tasarruf hedefi kaydedilemedi.", http.StatusInternalServerError)
		return
	}

	newlyUnlocked, _ := a.evaluateUserBadges(ctx, authUserID)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]any{
		"status":         "success",
		"goal":           buildGoalItem(id, req.Title, target, current, completedAt, createdAt),
		"newly_unlocked": newlyUnlocked,
	})
}

// POST /api/goals/{id}/contribute
func (a *App) ContributeGoalHandler(w http.ResponseWriter, r *http.Request) {
	authUserID, ok := r.Context().Value(middleware.UserIDKey).(int)
	if !ok || authUserID == 0 {
		http.Error(w, "Kullanıcı kimliği doğrulanamadı", http.StatusUnauthorized)
		return
	}

	goalID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || goalID <= 0 {
		http.Error(w, "Geçersiz hedef ID", http.StatusBadRequest)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	var req struct {
		Amount float64 `json:"amount"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Geçersiz JSON formatı", http.StatusBadRequest)
		return
	}

	addAmount, valid := sanitizeAmount(req.Amount)
	if !valid {
		http.Error(w, "Eklenecek tutar 0'dan büyük olmalıdır", http.StatusBadRequest)
		return
	}

	ctx := r.Context()
	var id int
	var title string
	var target, current float64
	var completedAt sql.NullTime
	var createdAt time.Time

	err = a.DB.QueryRowContext(ctx, `
		UPDATE savings_goals
		SET current_amount = current_amount + $1,
		    completed_at = CASE
		        WHEN completed_at IS NULL AND (current_amount + $1) >= target_amount THEN NOW()
		        ELSE completed_at
		    END
		WHERE id = $2 AND user_id = $3
		RETURNING id, title, target_amount, current_amount, completed_at, created_at`,
		addAmount, goalID, authUserID,
	).Scan(&id, &title, &target, &current, &completedAt, &createdAt)
	if err == sql.ErrNoRows {
		http.Error(w, "Tasarruf hedefi bulunamadı", http.StatusNotFound)
		return
	} else if err != nil {
		log.Printf("❌ Tasarruf hedefine ekleme yapılamadı (user_id=%d, goal_id=%d): %v", authUserID, goalID, err)
		http.Error(w, "Hedef güncellenemedi.", http.StatusInternalServerError)
		return
	}

	newlyUnlocked, _ := a.evaluateUserBadges(ctx, authUserID)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"status":         "success",
		"goal":           buildGoalItem(id, title, target, current, completedAt, createdAt),
		"newly_unlocked": newlyUnlocked,
	})
}

// DELETE /api/goals/{id}
func (a *App) DeleteGoalHandler(w http.ResponseWriter, r *http.Request) {
	authUserID, ok := r.Context().Value(middleware.UserIDKey).(int)
	if !ok || authUserID == 0 {
		http.Error(w, "Kullanıcı kimliği doğrulanamadı", http.StatusUnauthorized)
		return
	}

	goalID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || goalID <= 0 {
		http.Error(w, "Geçersiz hedef ID", http.StatusBadRequest)
		return
	}

	res, err := a.DB.ExecContext(
		r.Context(),
		`DELETE FROM savings_goals WHERE id = $1 AND user_id = $2`,
		goalID, authUserID,
	)
	if err != nil {
		log.Printf("❌ Tasarruf hedefi silinemedi (user_id=%d, goal_id=%d): %v", authUserID, goalID, err)
		http.Error(w, "Hedef silinemedi.", http.StatusInternalServerError)
		return
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		http.Error(w, "Tasarruf hedefi bulunamadı", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"status":  "success",
		"message": "Tasarruf hedefi silindi.",
	})
}
