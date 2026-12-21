package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"butce-takip/internal/middleware"
)

const (
	BadgeDisciplinedBudgeter = "DISCIPLINED_BUDGETER"
	BadgeGoalHunter          = "GOAL_HUNTER"
	BadgeConsistentLogger    = "CONSISTENT_LOGGER"
)

type BadgeStatus struct {
	Code            string     `json:"code"`
	Title           string     `json:"title"`
	Description     string     `json:"description"`
	Earned          bool       `json:"earned"`
	EarnedAt        *time.Time `json:"earned_at,omitempty"`
	ProgressCurrent int        `json:"progress_current"`
	ProgressTarget  int        `json:"progress_target"`
	ProgressText    string     `json:"progress_text"`
}

func (a *App) grantBadge(ctx context.Context, userID int, code string) (bool, error) {
	var inserted string
	err := a.DB.QueryRowContext(ctx, `
		INSERT INTO user_badges (user_id, badge_code)
		VALUES ($1, $2)
		ON CONFLICT (user_id, badge_code) DO NOTHING
		RETURNING badge_code`,
		userID, code,
	).Scan(&inserted)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (a *App) checkDisciplinedBudgeter(ctx context.Context, userID int) (bool, error) {
	var eligible bool
	err := a.DB.QueryRowContext(ctx, `
		WITH current_month AS (
			SELECT date_trunc('month', NOW() AT TIME ZONE 'Europe/Istanbul') AS cur_m
		),
		limit_count AS (
			SELECT COUNT(*) AS cnt FROM category_limits WHERE user_id = $1
		),
		completed_months AS (
			SELECT DISTINCT date_trunc('month', created_at AT TIME ZONE 'Europe/Istanbul') AS m
			FROM transactions, current_month
			WHERE user_id = $1
			  AND type = 'EXPENSE'
			  AND date_trunc('month', created_at AT TIME ZONE 'Europe/Istanbul') < current_month.cur_m
		)
		SELECT EXISTS (
			SELECT 1
			FROM completed_months cm, limit_count lc
			WHERE lc.cnt > 0
			  AND NOT EXISTS (
				SELECT 1
				FROM category_limits cl
				WHERE cl.user_id = $1
				  AND (
					SELECT COALESCE(SUM(t.amount), 0)
					FROM transactions t
					WHERE t.user_id = $1
					  AND t.type = 'EXPENSE'
					  AND t.category = cl.category
					  AND date_trunc('month', t.created_at AT TIME ZONE 'Europe/Istanbul') = cm.m
				  ) > cl.monthly_limit
			  )
		)`,
		userID,
	).Scan(&eligible)
	return eligible, err
}

func (a *App) checkGoalHunter(ctx context.Context, userID int) (bool, error) {
	var eligible bool
	err := a.DB.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM savings_goals
			WHERE user_id = $1
			  AND (completed_at IS NOT NULL OR current_amount >= target_amount)
		)`,
		userID,
	).Scan(&eligible)
	return eligible, err
}

func (a *App) getLoggingStreakStats(ctx context.Context, userID int) (maxStreak int, currentStreak int, err error) {
	err = a.DB.QueryRowContext(ctx, `
		WITH daily AS (
			SELECT DISTINCT (created_at AT TIME ZONE 'Europe/Istanbul')::date AS tx_date
			FROM transactions
			WHERE user_id = $1
		),
		grouped AS (
			SELECT
				tx_date,
				tx_date - (ROW_NUMBER() OVER (ORDER BY tx_date))::int AS grp
			FROM daily
		),
		streaks AS (
			SELECT
				COUNT(*)::int AS streak_len,
				MAX(tx_date) AS end_date
			FROM grouped
			GROUP BY grp
		)
		SELECT
			COALESCE(MAX(streak_len), 0)::int,
			COALESCE(MAX(CASE WHEN end_date >= (NOW() AT TIME ZONE 'Europe/Istanbul')::date - 1 THEN streak_len ELSE 0 END), 0)::int
		FROM streaks`,
		userID,
	).Scan(&maxStreak, &currentStreak)
	return maxStreak, currentStreak, err
}

// evaluateUserBadges tüm rozet kurallarını kontrol eder ve yeni kazanılanları kaydeder.
func (a *App) evaluateUserBadges(ctx context.Context, userID int) ([]string, error) {
	newlyUnlocked := make([]string, 0)

	if ok, err := a.checkDisciplinedBudgeter(ctx, userID); err == nil && ok {
		if granted, gErr := a.grantBadge(ctx, userID, BadgeDisciplinedBudgeter); gErr == nil && granted {
			newlyUnlocked = append(newlyUnlocked, BadgeDisciplinedBudgeter)
		}
	}

	if ok, err := a.checkGoalHunter(ctx, userID); err == nil && ok {
		if granted, gErr := a.grantBadge(ctx, userID, BadgeGoalHunter); gErr == nil && granted {
			newlyUnlocked = append(newlyUnlocked, BadgeGoalHunter)
		}
	}

	if maxStreak, _, err := a.getLoggingStreakStats(ctx, userID); err == nil && maxStreak >= 30 {
		if granted, gErr := a.grantBadge(ctx, userID, BadgeConsistentLogger); gErr == nil && granted {
			newlyUnlocked = append(newlyUnlocked, BadgeConsistentLogger)
		}
	}

	return newlyUnlocked, nil
}

// GET /api/badges
func (a *App) GetBadgesHandler(w http.ResponseWriter, r *http.Request) {
	authUserID, ok := r.Context().Value(middleware.UserIDKey).(int)
	if !ok || authUserID == 0 {
		http.Error(w, "Kullanıcı kimliği doğrulanamadı", http.StatusUnauthorized)
		return
	}

	ctx := r.Context()
	newlyUnlocked, err := a.evaluateUserBadges(ctx, authUserID)
	if err != nil {
		log.Printf("⚠️ Rozet değerlendirme hatası (user_id=%d): %v", authUserID, err)
	}

	// Kazanılmış rozetleri çek
	earnedMap := make(map[string]time.Time)
	rows, err := a.DB.QueryContext(ctx, `SELECT badge_code, earned_at FROM user_badges WHERE user_id = $1`, authUserID)
	if err != nil {
		log.Printf("❌ Rozetler okunamadı (user_id=%d): %v", authUserID, err)
		http.Error(w, "Rozetler alınamadı.", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	for rows.Next() {
		var code string
		var earnedAt time.Time
		if err := rows.Scan(&code, &earnedAt); err == nil {
			earnedMap[code] = earnedAt
		}
	}

	// 1. Disiplinli Bütçeci için bu ayki limit durumu
	var totalLimits, safeLimits int
	_ = a.DB.QueryRowContext(ctx, `
		WITH cur_month AS (
			SELECT date_trunc('month', NOW() AT TIME ZONE 'Europe/Istanbul') AS m
		)
		SELECT
			COUNT(*)::int,
			COUNT(*) FILTER (
				WHERE COALESCE((
					SELECT SUM(t.amount)
					FROM transactions t, cur_month
					WHERE t.user_id = $1
					  AND t.type = 'EXPENSE'
					  AND t.category = cl.category
					  AND date_trunc('month', t.created_at AT TIME ZONE 'Europe/Istanbul') = cur_month.m
				), 0) <= cl.monthly_limit
			)::int
		FROM category_limits cl
		WHERE cl.user_id = $1`,
		authUserID,
	).Scan(&totalLimits, &safeLimits)

	// 2. Hedef Avcısı için en yüksek hedef ilerlemesi
	var goalCount, bestGoalPct int
	_ = a.DB.QueryRowContext(ctx, `
		SELECT
			COUNT(*)::int,
			COALESCE(MAX(LEAST(100, ROUND((current_amount / target_amount) * 100)))::int, 0)
		FROM savings_goals
		WHERE user_id = $1`,
		authUserID,
	).Scan(&goalCount, &bestGoalPct)

	// 3. Düzenli Kayıtçı için aktif seri
	maxStreak, currentStreak, _ := a.getLoggingStreakStats(ctx, authUserID)

	// Yanıtı oluştur
	disciplined := BadgeStatus{
		Code:            BadgeDisciplinedBudgeter,
		Title:           "Disiplinli Bütçeci",
		Description:     "Bir ayı hiçbir kategori limitini aşmadan tamamla.",
		ProgressCurrent: safeLimits,
		ProgressTarget:  totalLimits,
	}
	if t, ok := earnedMap[BadgeDisciplinedBudgeter]; ok {
		disciplined.Earned = true
		disciplined.EarnedAt = &t
		disciplined.ProgressCurrent = 1
		disciplined.ProgressTarget = 1
		disciplined.ProgressText = "Kazanıldı"
	} else if totalLimits == 0 {
		disciplined.ProgressText = "Henüz kategori limiti tanımlı değil"
	} else {
		disciplined.ProgressText = fmt.Sprintf("Bu ay: %d/%d limit güvenli", safeLimits, totalLimits)
	}

	goalHunter := BadgeStatus{
		Code:            BadgeGoalHunter,
		Title:           "Hedef Avcısı",
		Description:     "İlk tasarruf hedefini %100 tamamla.",
		ProgressCurrent: bestGoalPct,
		ProgressTarget:  100,
	}
	if t, ok := earnedMap[BadgeGoalHunter]; ok {
		goalHunter.Earned = true
		goalHunter.EarnedAt = &t
		goalHunter.ProgressCurrent = 100
		goalHunter.ProgressTarget = 100
		goalHunter.ProgressText = "Kazanıldı"
	} else if goalCount == 0 {
		goalHunter.ProgressText = "Henüz tasarruf hedefi yok"
	} else {
		goalHunter.ProgressText = fmt.Sprintf("En yakın hedef: %%%d", bestGoalPct)
	}

	displayStreak := currentStreak
	if maxStreak >= 30 {
		displayStreak = 30
	}
	consistent := BadgeStatus{
		Code:            BadgeConsistentLogger,
		Title:           "Düzenli Kayıtçı",
		Description:     "30 gün üst üste en az bir işlem kaydı gir.",
		ProgressCurrent: displayStreak,
		ProgressTarget:  30,
	}
	if t, ok := earnedMap[BadgeConsistentLogger]; ok {
		consistent.Earned = true
		consistent.EarnedAt = &t
		consistent.ProgressCurrent = 30
		consistent.ProgressText = "30 / 30 gün — Kazanıldı"
	} else {
		consistent.ProgressText = fmt.Sprintf("Aktif seri: %d / 30 gün", currentStreak)
	}

	badges := []BadgeStatus{disciplined, goalHunter, consistent}
	earnedCount := 0
	for _, b := range badges {
		if b.Earned {
			earnedCount++
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"status":         "success",
		"earned_count":   earnedCount,
		"total_count":    len(badges),
		"newly_unlocked": newlyUnlocked,
		"badges":         badges,
	})
}
