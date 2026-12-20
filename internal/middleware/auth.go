package middleware

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/redis/go-redis/v9"
)

type contextKey string

const (
	UserIDKey      contextKey = "user_id"
	AccountTypeKey contextKey = "account_type"
	SessionIDKey   contextKey = "session_id"
)

func RequireAuth(rdb *redis.Client, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if rdb == nil {
			http.Error(w, "Oturum doğrulama servisi kullanılamıyor", http.StatusServiceUnavailable)
			return
		}

		cookie, err := r.Cookie("session_id")
		if err != nil {
			http.Error(w, "Yetkisiz erişim: Oturum bulunamadı", http.StatusUnauthorized)
			return
		}

		sessionID := strings.TrimSpace(cookie.Value)
		if sessionID == "" {
			http.Error(w, "Yetkisiz erişim: Oturum bulunamadı", http.StatusUnauthorized)
			return
		}

		val, err := rdb.Get(r.Context(), fmt.Sprintf("session:%s", sessionID)).Result()
		if err != nil {
			http.Error(w, "Yetkisiz erişim: Geçersiz veya süresi dolmuş oturum", http.StatusUnauthorized)
			return
		}

		// "userID:accountType" formatını ayrıştır
		parts := strings.SplitN(val, ":", 2)
		userID, err := strconv.Atoi(parts[0])
		if err != nil {
			http.Error(w, "Oturum verisi bozuk", http.StatusInternalServerError)
			return
		}

		accountType := "INDIVIDUAL"
		if len(parts) == 2 {
			accountType = parts[1]
		}

		ctx := context.WithValue(r.Context(), UserIDKey, userID)
		ctx = context.WithValue(ctx, AccountTypeKey, accountType)
		ctx = context.WithValue(ctx, SessionIDKey, sessionID)
		next(w, r.WithContext(ctx))
	}
}
