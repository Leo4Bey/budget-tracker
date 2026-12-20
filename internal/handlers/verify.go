package handlers

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"

	"butce-takip/internal/mail"

	"github.com/redis/go-redis/v9"
)

const (
	verificationCodeTTL  = 10 * time.Minute
	verificationCooldown = 120 * time.Second
	maxVerifyAttempts    = 5
)

var attemptIncrScript = redis.NewScript(`
local current = redis.call("INCR", KEYS[1])
if current == 1 then
	redis.call("PEXPIRE", KEYS[1], ARGV[1])
end
return current
`)

func incrAttemptWithTTL(ctx context.Context, rdb *redis.Client, key string, ttl time.Duration) (int64, error) {
	return attemptIncrScript.Run(ctx, rdb, []string{key}, ttl.Milliseconds()).Int64()
}

type CooldownError struct {
	RemainingSeconds int
}

func (e *CooldownError) Error() string {
	return fmt.Sprintf("Yeni doğrulama kodu istemek için lütfen %d saniye bekleyin.", e.RemainingSeconds)
}

func generate6DigitCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(900000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()+100000), nil
}

func (a *App) IssueVerificationCode(ctx context.Context, email string) error {
	if a.RedisClient == nil {
		return fmt.Errorf("doğrulama servisi için Redis gerekli")
	}

	normalizedEmail := strings.ToLower(strings.TrimSpace(email))
	cooldownKey := "verify_cooldown:" + normalizedEmail
	codeKey := "verify_email:" + normalizedEmail
	attemptsKey := "verify_attempts:" + normalizedEmail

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

	if err := mail.SendVerificationCode(normalizedEmail, code); err != nil {
		a.RedisClient.Del(ctx, codeKey, cooldownKey, attemptsKey)
		return err
	}

	return nil
}

// POST /api/verify-email
func (a *App) VerifyEmailHandler(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)

	var req struct {
		Email string `json:"email"`
		Code  string `json:"code"`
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

	if a.RedisClient == nil {
		http.Error(w, "Servis geçici olarak kullanılamıyor. Lütfen daha sonra tekrar deneyin.", http.StatusInternalServerError)
		return
	}

	ctx := r.Context()
	codeKey := "verify_email:" + email
	attemptsKey := "verify_attempts:" + email
	cooldownKey := "verify_cooldown:" + email

	savedCode, err := a.RedisClient.Get(ctx, codeKey).Result()
	if err != nil || savedCode == "" {
		http.Error(w, "Doğrulama kodu hatalı veya süresi dolmuş", http.StatusBadRequest)
		return
	}

	// Karşılaştırmadan ÖNCE atomik deneme artırımı (paralel istek yarışını kapatır)
	attempts, err := incrAttemptWithTTL(ctx, a.RedisClient, attemptsKey, verificationCodeTTL)
	if err != nil {
		log.Printf("❌ Doğrulama deneme sayacı hatası (%s): %v", email, err)
		http.Error(w, "İşlem sırasında bir hata oluştu. Lütfen tekrar deneyin.", http.StatusInternalServerError)
		return
	}
	if attempts > maxVerifyAttempts {
		a.RedisClient.Del(ctx, codeKey, attemptsKey)
		http.Error(w, "Çok fazla hatalı deneme yapıldı. Lütfen yeni bir doğrulama kodu isteyin.", http.StatusTooManyRequests)
		return
	}

	if subtle.ConstantTimeCompare([]byte(savedCode), []byte(code)) != 1 {
		if attempts >= maxVerifyAttempts {
			a.RedisClient.Del(ctx, codeKey, attemptsKey)
			http.Error(w, "Çok fazla hatalı deneme yapıldı. Lütfen yeni bir doğrulama kodu isteyin.", http.StatusTooManyRequests)
			return
		}
		http.Error(w, "Doğrulama kodu hatalı veya süresi dolmuş", http.StatusBadRequest)
		return
	}

	res, err := a.DB.ExecContext(ctx, `UPDATE users SET is_verified = TRUE WHERE LOWER(email) = $1`, email)
	if err != nil {
		log.Printf("❌ Hesap doğrulama veritabanı hatası (%s): %v", email, err)
		http.Error(w, "Hesap doğrulanamadı. Lütfen daha sonra tekrar deneyin.", http.StatusInternalServerError)
		return
	}

	affected, _ := res.RowsAffected()
	if affected == 0 {
		http.Error(w, "Kullanıcı bulunamadı", http.StatusNotFound)
		return
	}

	a.RedisClient.Del(ctx, codeKey, cooldownKey, attemptsKey)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"status":  "success",
		"message": "E-posta adresiniz başarıyla doğrulandı. Şimdi giriş yapabilirsiniz.",
	})
}

// POST /api/resend-verification
func (a *App) ResendVerificationHandler(w http.ResponseWriter, r *http.Request) {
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
	cooldownKey := "verify_cooldown:" + email
	if ttl, err := a.RedisClient.TTL(ctx, cooldownKey).Result(); err == nil && ttl > 0 {
		waitSec := int(ttl.Seconds())
		if waitSec < 1 {
			waitSec = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(waitSec))
		http.Error(w, (&CooldownError{RemainingSeconds: waitSec}).Error(), http.StatusTooManyRequests)
		return
	}

	const genericMsg = "Bu e-posta adresi doğrulanmamış bir hesaba aitse yeni doğrulama kodu gönderildi."

	var isVerified bool
	err := a.DB.QueryRowContext(ctx, `SELECT is_verified FROM users WHERE LOWER(email) = $1`, email).Scan(&isVerified)
	if err == sql.ErrNoRows || (err == nil && isVerified) {
		a.RedisClient.Set(ctx, cooldownKey, "1", verificationCooldown)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"status":  "success",
			"message": genericMsg,
		})
		return
	} else if err != nil {
		log.Printf("❌ Doğrulama tekrar gönderim sorgu hatası (%s): %v", email, err)
		http.Error(w, "İşlem sırasında bir hata oluştu. Lütfen daha sonra tekrar deneyin.", http.StatusInternalServerError)
		return
	}

	if err := a.IssueVerificationCode(ctx, email); err != nil {
		var cdErr *CooldownError
		if errors.As(err, &cdErr) {
			w.Header().Set("Retry-After", strconv.Itoa(cdErr.RemainingSeconds))
			http.Error(w, cdErr.Error(), http.StatusTooManyRequests)
			return
		}
		log.Printf("❌ Doğrulama kodu tekrar gönderilemedi (%s): %v", email, err)
		http.Error(w, "Kod gönderilemedi. Lütfen daha sonra tekrar deneyin.", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"status":  "success",
		"message": genericMsg,
	})
}
