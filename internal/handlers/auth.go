package handlers

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"butce-takip/internal/models"

	"golang.org/x/crypto/bcrypt"
)

func isProductionEnv() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "production")
}

func generateSessionID() (string, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes), nil
}

func hasControlChars(s string) bool {
	return strings.ContainsAny(s, "\x00\r\n\t")
}

func isValidLength(s string, min, max int) bool {
	n := utf8.RuneCountInString(s)
	return n >= min && n <= max
}

func isValidPassword(pw string) bool {
	return !hasControlChars(pw) && utf8.RuneCountInString(pw) >= 6 && len(pw) <= 72
}

func isValidEmail(email string) bool {
	if email == "" || hasControlChars(email) || strings.Contains(email, " ") {
		return false
	}
	if !isValidLength(email, 5, 150) {
		return false
	}
	atIdx := strings.Index(email, "@")
	if atIdx <= 0 || atIdx == len(email)-1 {
		return false
	}
	domain := email[atIdx+1:]
	return strings.Contains(domain, ".") && !strings.HasPrefix(domain, ".") && !strings.HasSuffix(domain, ".")
}

func isValidTaxNumber(taxNo string) bool {
	if len(taxNo) < 8 || len(taxNo) > 20 || hasControlChars(taxNo) || strings.Contains(taxNo, " ") {
		return false
	}
	for i := 0; i < len(taxNo); i++ {
		c := taxNo[i]
		isDigit := c >= '0' && c <= '9'
		isUpper := c >= 'A' && c <= 'Z'
		if !isDigit && !isUpper {
			return false
		}
	}
	return true
}

// 1. Bireysel Kullanıcı Kaydı
func (a *App) RegisterIndividualHandler(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	var req models.IndividualRegisterRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Geçersiz JSON formatı veya çok büyük istek gövdesi", http.StatusBadRequest)
		return
	}

	req.FullName = strings.TrimSpace(req.FullName)
	req.Email = strings.TrimSpace(strings.ToLower(req.Email))

	if hasControlChars(req.FullName) || !isValidLength(req.FullName, 2, 100) {
		http.Error(w, "Ad soyad 2 ile 100 karakter arasında olmalı ve satır/kontrol karakteri içermemelidir", http.StatusBadRequest)
		return
	}
	if !isValidEmail(req.Email) {
		http.Error(w, "Geçerli bir e-posta adresi giriniz", http.StatusBadRequest)
		return
	}
	if !isValidPassword(req.Password) {
		http.Error(w, "Şifre en az 6 karakter, en fazla 72 bayt olmalı ve kontrol karakteri içermemelidir", http.StatusBadRequest)
		return
	}

	hashedBytes, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		log.Printf("❌ Bireysel kayıt şifre hash hatası (%s): %v", req.Email, err)
		http.Error(w, "Şifre işlenirken hata oluştu", http.StatusInternalServerError)
		return
	}

	ctx := r.Context()
	query := `INSERT INTO users (full_name, email, password_hash, account_type) 
	          VALUES ($1, $2, $3, 'INDIVIDUAL') RETURNING id`
	var userID int
	err = a.DB.QueryRowContext(ctx, query, req.FullName, req.Email, string(hashedBytes)).Scan(&userID)
	if err != nil {
		if strings.Contains(err.Error(), "unique") || strings.Contains(err.Error(), "duplicate") {
			http.Error(w, "Bu e-posta adresi zaten kayıtlı", http.StatusConflict)
			return
		}
		log.Printf("❌ Bireysel kayıt DB hatası (%s): %v", req.Email, err)
		http.Error(w, "Kayıt işlemi sırasında bir hata oluştu. Lütfen daha sonra tekrar deneyin.", http.StatusInternalServerError)
		return
	}

	if err := a.IssueVerificationCode(ctx, req.Email); err != nil {
		log.Printf("❌ Doğrulama maili gönderilemedi (%s): %v", req.Email, err)
		_, _ = a.DB.ExecContext(ctx, `DELETE FROM users WHERE id = $1`, userID)
		if a.RedisClient != nil {
			a.RedisClient.Del(ctx, "verify_email:"+req.Email, "verify_cooldown:"+req.Email, "verify_attempts:"+req.Email)
		}
		http.Error(w, "Doğrulama e-postası gönderilemedi. Lütfen daha sonra tekrar deneyin.", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]any{
		"status":                "success",
		"user_id":               userID,
		"account_type":          "INDIVIDUAL",
		"requires_verification": true,
		"email":                 req.Email,
		"message":               "Bireysel hesap oluşturuldu. E-posta adresinize gönderilen 6 haneli doğrulama kodunu girin.",
	})
}

// 2. Kurumsal (Şirket) Kullanıcı Kaydı - SQL Transaction ile Atomik Kayıt
func (a *App) RegisterCorporateHandler(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	var req models.CorporateRegisterRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Geçersiz JSON formatı veya çok büyük istek gövdesi", http.StatusBadRequest)
		return
	}

	req.FullName = strings.TrimSpace(req.FullName)
	req.Email = strings.TrimSpace(strings.ToLower(req.Email))
	req.CompanyName = strings.TrimSpace(req.CompanyName)
	req.TaxNumber = strings.ToUpper(strings.TrimSpace(req.TaxNumber))
	req.TaxOffice = strings.TrimSpace(req.TaxOffice)

	if hasControlChars(req.FullName) || !isValidLength(req.FullName, 2, 100) {
		http.Error(w, "Yetkili adı soyadı 2 ile 100 karakter arasında olmalıdır", http.StatusBadRequest)
		return
	}
	if !isValidEmail(req.Email) {
		http.Error(w, "Geçerli bir e-posta adresi giriniz", http.StatusBadRequest)
		return
	}
	if !isValidPassword(req.Password) {
		http.Error(w, "Şifre en az 6 karakter, en fazla 72 bayt olmalı ve kontrol karakteri içermemelidir", http.StatusBadRequest)
		return
	}
	if hasControlChars(req.CompanyName) || !isValidLength(req.CompanyName, 2, 150) {
		http.Error(w, "Şirket unvanı 2 ile 150 karakter arasında olmalıdır", http.StatusBadRequest)
		return
	}
	if !isValidTaxNumber(req.TaxNumber) {
		http.Error(w, "Vergi numarası 8 ile 20 karakter arasında, boşluksuz ve yalnızca harf/rakam olmalıdır", http.StatusBadRequest)
		return
	}
	if req.TaxOffice != "" && (hasControlChars(req.TaxOffice) || !isValidLength(req.TaxOffice, 2, 100)) {
		http.Error(w, "Vergi dairesi adı 2 ile 100 karakter arasında olmalıdır", http.StatusBadRequest)
		return
	}

	hashedBytes, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		log.Printf("❌ Kurumsal kayıt şifre hash hatası (%s): %v", req.Email, err)
		http.Error(w, "Şifre işlenirken hata oluştu", http.StatusInternalServerError)
		return
	}

	ctx := r.Context()
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		log.Printf("❌ Kurumsal kayıt transaction başlatılamadı (%s): %v", req.Email, err)
		http.Error(w, "İşlem başlatılamadı", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	var userID int
	userQuery := `INSERT INTO users (full_name, email, password_hash, account_type) 
	              VALUES ($1, $2, $3, 'CORPORATE') RETURNING id`
	err = tx.QueryRowContext(ctx, userQuery, req.FullName, req.Email, string(hashedBytes)).Scan(&userID)
	if err != nil {
		if strings.Contains(err.Error(), "unique") || strings.Contains(err.Error(), "duplicate") {
			http.Error(w, "Bu e-posta adresi zaten kayıtlı", http.StatusConflict)
			return
		}
		log.Printf("❌ Kurumsal kullanıcı DB hatası (%s): %v", req.Email, err)
		http.Error(w, "Kullanıcı kaydı oluşturulamadı. Lütfen daha sonra tekrar deneyin.", http.StatusInternalServerError)
		return
	}

	profileQuery := `INSERT INTO company_profiles (user_id, company_name, tax_number, tax_office) 
	                 VALUES ($1, $2, $3, $4)`
	_, err = tx.ExecContext(ctx, profileQuery, userID, req.CompanyName, req.TaxNumber, req.TaxOffice)
	if err != nil {
		if strings.Contains(err.Error(), "unique") || strings.Contains(err.Error(), "duplicate") {
			http.Error(w, "Bu vergi numarası sistemde zaten kayıtlı", http.StatusConflict)
			return
		}
		log.Printf("❌ Şirket profili DB hatası (%s): %v", req.Email, err)
		http.Error(w, "Şirket profili oluşturulamadı. Lütfen daha sonra tekrar deneyin.", http.StatusInternalServerError)
		return
	}

	if err := a.IssueVerificationCode(ctx, req.Email); err != nil {
		log.Printf("❌ Kurumsal doğrulama maili gönderilemedi (%s): %v", req.Email, err)
		if a.RedisClient != nil {
			a.RedisClient.Del(ctx, "verify_email:"+req.Email, "verify_cooldown:"+req.Email, "verify_attempts:"+req.Email)
		}
		http.Error(w, "Doğrulama e-postası gönderilemedi. Lütfen daha sonra tekrar deneyin.", http.StatusInternalServerError)
		return
	}

	if err := tx.Commit(); err != nil {
		log.Printf("❌ Kurumsal kayıt commit hatası (%s): %v", req.Email, err)
		if a.RedisClient != nil {
			a.RedisClient.Del(ctx, "verify_email:"+req.Email, "verify_cooldown:"+req.Email, "verify_attempts:"+req.Email)
		}
		http.Error(w, "Kayıt onaylanamadı", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]any{
		"status":                "success",
		"user_id":               userID,
		"account_type":          "CORPORATE",
		"company_name":          req.CompanyName,
		"requires_verification": true,
		"email":                 req.Email,
		"message":               "Kurumsal hesap oluşturuldu. E-posta adresinize gönderilen 6 haneli doğrulama kodunu girin.",
	})
}

// 3. Ortak Giriş (Login) Handler'ı
func (a *App) LoginHandler(w http.ResponseWriter, r *http.Request) {
	if a.RedisClient == nil {
		http.Error(w, "Oturum servisi şu an aktif değil", http.StatusServiceUnavailable)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	var req models.LoginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Geçersiz JSON formatı veya çok büyük istek gövdesi", http.StatusBadRequest)
		return
	}

	req.Email = strings.TrimSpace(strings.ToLower(req.Email))
	if !isValidEmail(req.Email) || req.Password == "" || len(req.Password) > 72 {
		http.Error(w, "Geçerli e-posta ve şifre giriniz", http.StatusBadRequest)
		return
	}

	ctx := r.Context()
	var userID int
	var fullName, passwordHash, accountType string
	var isVerified bool

	query := `SELECT id, full_name, password_hash, account_type, is_verified FROM users WHERE LOWER(email) = $1`
	err := a.DB.QueryRowContext(ctx, query, req.Email).Scan(&userID, &fullName, &passwordHash, &accountType, &isVerified)
	if err == sql.ErrNoRows {
		http.Error(w, "E-posta veya şifre hatalı", http.StatusUnauthorized)
		return
	} else if err != nil {
		log.Printf("❌ Login DB hatası (%s): %v", req.Email, err)
		http.Error(w, "Veritabanı hatası", http.StatusInternalServerError)
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(req.Password)); err != nil {
		http.Error(w, "E-posta veya şifre hatalı", http.StatusUnauthorized)
		return
	}

	if !isVerified {
		verifyKey := "verify_email:" + req.Email
		if a.RedisClient.Exists(ctx, verifyKey).Val() == 0 {
			_ = a.IssueVerificationCode(ctx, req.Email)
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]any{
			"status":                "error",
			"requires_verification": true,
			"email":                 req.Email,
			"message":               "Giriş yapmadan önce e-posta adresinize gönderilen 6 haneli doğrulama kodunu onaylamalısınız.",
		})
		return
	}

	sessionID, err := generateSessionID()
	if err != nil {
		log.Printf("❌ Oturum anahtarı üretilemedi: %v", err)
		http.Error(w, "Oturum anahtarı üretilemedi", http.StatusInternalServerError)
		return
	}

	redisKey := fmt.Sprintf("session:%s", sessionID)
	redisVal := fmt.Sprintf("%d:%s", userID, accountType)
	userSessionsKey := fmt.Sprintf("user_sessions:%d", userID)

	pipe := a.RedisClient.Pipeline()
	pipe.Set(ctx, redisKey, redisVal, 24*time.Hour)
	pipe.SAdd(ctx, userSessionsKey, sessionID)
	pipe.Expire(ctx, userSessionsKey, 24*time.Hour)
	if _, err := pipe.Exec(ctx); err != nil {
		log.Printf("❌ Oturum Redis'e kaydedilemedi (user_id=%d): %v", userID, err)
		http.Error(w, "Oturum kaydedilemedi", http.StatusInternalServerError)
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     "session_id",
		Value:    sessionID,
		Path:     "/",
		HttpOnly: true,
		Secure:   isProductionEnv(),
		MaxAge:   86400,
		SameSite: http.SameSiteLaxMode,
	})

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"status":       "success",
		"message":      "Giriş başarılı",
		"user_id":      userID,
		"full_name":    fullName,
		"account_type": accountType,
	})
}
