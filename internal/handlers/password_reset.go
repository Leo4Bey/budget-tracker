package handlers

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"butce-takip/internal/mail"

	"golang.org/x/crypto/bcrypt"
)

const maxResetAttempts = 5

func (a *App) InvalidateUserSessions(ctx context.Context, userID int) {
	if a.RedisClient == nil || userID <= 0 {
		return
	}

	setKey := fmt.Sprintf("user_sessions:%d", userID)
	sessionIDs, err := a.RedisClient.SMembers(ctx, setKey).Result()
	if err != nil {
		log.Printf("⚠️ Kullanıcı oturumları okunamadı (user_id=%d): %v", userID, err)
		return
	}

	keysToDelete := make([]string, 0, len(sessionIDs)+1)
	for _, sid := range sessionIDs {
		if sid != "" {
			keysToDelete = append(keysToDelete, "session:"+sid)
		}
	}
	keysToDelete = append(keysToDelete, setKey)

	if err := a.RedisClient.Del(ctx, keysToDelete...).Err(); err != nil {
		log.Printf("⚠️ Kullanıcı oturumları silinemedi (user_id=%d): %v", userID, err)
	}
}

func (a *App) IssuePasswordResetCode(ctx context.Context, email string) error {
	if a.RedisClient == nil {
		return errors.New("şifre sıfırlama servisi için Redis gerekli")
	}

	normalizedEmail := strings.ToLower(strings.TrimSpace(email))
	cooldownKey := "reset_cooldown:" + normalizedEmail
	codeKey := "reset_pwd:" + normalizedEmail
	attemptsKey := "reset_attempts:" + normalizedEmail

	if ttl, err := a.RedisClient.TTL(ctx, cooldownKey).Result(); err == nil && ttl > 0 {
		waitSec := int(ttl.Seconds())
		if waitSec < 1 {
			waitSec = 1
		}
		return &CooldownError{RemainingSeconds: waitSec}
	}

	code, err := generate6DigitCode()
	if err != nil {
		return err
	}

	if err := a.RedisClient.Set(ctx, codeKey, code, verificationCodeTTL).Err(); err != nil {
		return err
	}
	if err := a.RedisClient.Set(ctx, cooldownKey, "1", verificationCooldown).Err(); err != nil {
		a.RedisClient.Del(ctx, codeKey)
		return err
	}
	a.RedisClient.Del(ctx, attemptsKey)

	if err := mail.SendPasswordResetCode(normalizedEmail, code); err != nil {
		a.RedisClient.Del(ctx, codeKey, cooldownKey, attemptsKey)
		return err
	}

	return nil
}

// POST /api/forgot-password
func (a *App) ForgotPasswordHandler(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)

	var req struct {
		Email string `json:"email"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Geçersiz istek formatı", http.StatusBadRequest)
		return
	}

	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" {
		http.Error(w, "E-posta adresi zorunludur", http.StatusBadRequest)
		return
	}

	if a.RedisClient == nil {
		http.Error(w, "Servis geçici olarak kullanılamıyor. Lütfen daha sonra tekrar deneyin.", http.StatusInternalServerError)
		return
	}

	ctx := r.Context()
	cooldownKey := "reset_cooldown:" + email
	if ttl, err := a.RedisClient.TTL(ctx, cooldownKey).Result(); err == nil && ttl > 0 {
		waitSec := int(ttl.Seconds())
		if waitSec < 1 {
			waitSec = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(waitSec))
		http.Error(w, (&CooldownError{RemainingSeconds: waitSec}).Error(), http.StatusTooManyRequests)
		return
	}

	var exists int
	err := a.DB.QueryRowContext(ctx, `SELECT 1 FROM users WHERE LOWER(email) = $1`, email).Scan(&exists)
	if err == sql.ErrNoRows {
		a.RedisClient.Set(ctx, cooldownKey, "1", verificationCooldown)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"status":  "success",
			"message": "Bu e-posta adresi sistemde kayıtlıysa 6 haneli şifre sıfırlama kodu gönderildi.",
		})
		return
	} else if err != nil {
		log.Printf("❌ Şifre sıfırlama sorgu hatası (%s): %v", email, err)
		http.Error(w, "İşlem sırasında bir hata oluştu. Lütfen daha sonra tekrar deneyin.", http.StatusInternalServerError)
		return
	}

	if err := a.IssuePasswordResetCode(ctx, email); err != nil {
		var cdErr *CooldownError
		if errors.As(err, &cdErr) {
			w.Header().Set("Retry-After", strconv.Itoa(cdErr.RemainingSeconds))
			http.Error(w, cdErr.Error(), http.StatusTooManyRequests)
			return
		}
		log.Printf("❌ Şifre sıfırlama kodu gönderilemedi (%s): %v", email, err)
		http.Error(w, "Kod gönderilemedi. Lütfen daha sonra tekrar deneyin.", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"status":  "success",
		"message": "Bu e-posta adresi sistemde kayıtlıysa 6 haneli şifre sıfırlama kodu gönderildi.",
	})
}

// POST /api/reset-password
func (a *App) ResetPasswordHandler(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)

	var req struct {
		Email       string `json:"email"`
		Code        string `json:"code"`
		NewPassword string `json:"new_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Geçersiz istek formatı", http.StatusBadRequest)
		return
	}

	email := strings.ToLower(strings.TrimSpace(req.Email))
	code := strings.TrimSpace(req.Code)

	if email == "" || len(code) != 6 {
		http.Error(w, "E-posta ve 6 haneli doğrulama kodu zorunludur", http.StatusBadRequest)
		return
	}
	if utf8.RuneCountInString(req.NewPassword) < 6 || len(req.NewPassword) > 72 {
		http.Error(w, "Yeni şifre en az 6 karakter ve en fazla 72 bayt olmalıdır", http.StatusBadRequest)
		return
	}

	if a.RedisClient == nil {
		http.Error(w, "Servis geçici olarak kullanılamıyor. Lütfen daha sonra tekrar deneyin.", http.StatusInternalServerError)
		return
	}

	ctx := r.Context()
	codeKey := "reset_pwd:" + email
	attemptsKey := "reset_attempts:" + email
	cooldownKey := "reset_cooldown:" + email

	savedCode, err := a.RedisClient.Get(ctx, codeKey).Result()
	if err != nil || savedCode == "" {
		http.Error(w, "Sıfırlama kodu geçersiz veya süresi dolmuş", http.StatusBadRequest)
		return
	}

	// Karşılaştırmadan ÖNCE atomik deneme artırımı
	attempts, err := incrAttemptWithTTL(ctx, a.RedisClient, attemptsKey, verificationCodeTTL)
	if err != nil {
		log.Printf("❌ Şifre sıfırlama deneme sayacı hatası (%s): %v", email, err)
		http.Error(w, "İşlem sırasında bir hata oluştu. Lütfen tekrar deneyin.", http.StatusInternalServerError)
		return
	}
	if attempts > maxResetAttempts {
		a.RedisClient.Del(ctx, codeKey, attemptsKey)
		http.Error(w, "Çok fazla hatalı deneme yapıldı. Lütfen yeni bir sıfırlama kodu isteyin.", http.StatusTooManyRequests)
		return
	}

	if subtle.ConstantTimeCompare([]byte(savedCode), []byte(code)) != 1 {
		if attempts >= maxResetAttempts {
			a.RedisClient.Del(ctx, codeKey, attemptsKey)
			http.Error(w, "Çok fazla hatalı deneme yapıldı. Lütfen yeni bir sıfırlama kodu isteyin.", http.StatusTooManyRequests)
			return
		}
		http.Error(w, "Sıfırlama kodu hatalı", http.StatusBadRequest)
		return
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		log.Printf("❌ Şifre hashlenemedi (%s): %v", email, err)
		http.Error(w, "Şifre işlenemedi. Lütfen tekrar deneyin.", http.StatusInternalServerError)
		return
	}

	var userID int
	err = a.DB.QueryRowContext(ctx, `UPDATE users SET password_hash = $1 WHERE LOWER(email) = $2 RETURNING id`, string(hashed), email).Scan(&userID)
	if err == sql.ErrNoRows {
		http.Error(w, "Kullanıcı bulunamadı", http.StatusNotFound)
		return
	}
	if err != nil {
		log.Printf("❌ Şifre güncellenemedi (%s): %v", email, err)
		http.Error(w, "Şifre güncellenemedi. Lütfen daha sonra tekrar deneyin.", http.StatusInternalServerError)
		return
	}

	a.RedisClient.Del(ctx, codeKey, cooldownKey, attemptsKey)
	a.InvalidateUserSessions(ctx, userID)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"status":  "success",
		"message": "Şifreniz başarıyla güncellendi. Yeni şifrenizle giriş yapabilirsiniz.",
	})
}
