package middleware

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

var rateLimitScript = redis.NewScript(`
local current = redis.call("INCR", KEYS[1])
if current == 1 then
	redis.call("PEXPIRE", KEYS[1], ARGV[1])
end
return current
`)

// Varsayılan güvenilen proxy aralıkları: localhost (IPv4/IPv6) ve Docker iç ağı.
// Farklı proxy IP'si kullanıyorsan .env içine TRUSTED_PROXIES="127.0.0.1,172.16.0.0/12" yazabilirsin.
var defaultTrustedCIDRs = parseCIDRs([]string{
	"127.0.0.0/8",
	"::1/128",
	"172.16.0.0/12",
})

func parseCIDRs(entries []string) []*net.IPNet {
	var nets []*net.IPNet
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if !strings.Contains(entry, "/") {
			if strings.Contains(entry, ":") {
				entry += "/128"
			} else {
				entry += "/32"
			}
		}
		if _, ipNet, err := net.ParseCIDR(entry); err == nil {
			nets = append(nets, ipNet)
		}
	}
	return nets
}

func isTrustedProxy(remoteHost string) bool {
	ip := net.ParseIP(remoteHost)
	if ip == nil {
		return false
	}

	cidrs := defaultTrustedCIDRs
	if custom := strings.TrimSpace(os.Getenv("TRUSTED_PROXIES")); custom != "" {
		cidrs = parseCIDRs(strings.Split(custom, ","))
	}

	for _, ipNet := range cidrs {
		if ipNet.Contains(ip) {
			return true
		}
	}
	return false
}

func parseValidIP(raw string) string {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return ""
	}
	if ip := net.ParseIP(cleaned); ip != nil {
		return ip.String()
	}
	return ""
}

func getClientIP(r *http.Request) string {
	remoteHost, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		remoteHost = strings.TrimSpace(r.RemoteAddr)
	}

	// İstek güvendiğimiz proxy'den gelmiyorsa istemci başlıklarına asla güvenme.
	if !isTrustedProxy(remoteHost) {
		return remoteHost
	}

	// Cloudflare kullanıyorsan .env içinde TRUST_CLOUDFLARE=true tanımla
	// (ve sunucuda 80/443 portlarını yalnızca Cloudflare IP'lerine aç).
	if strings.EqualFold(strings.TrimSpace(os.Getenv("TRUST_CLOUDFLARE")), "true") {
		if cfIP := parseValidIP(r.Header.Get("CF-Connecting-IP")); cfIP != "" {
			return cfIP
		}
	}

	// Nginx tarafından `$remote_addr` ile ezilen X-Real-IP başlığını oku.
	if xrip := parseValidIP(r.Header.Get("X-Real-IP")); xrip != "" {
		return xrip
	}

	return remoteHost
}

// RateLimit: Belirtilen sürede (window) en fazla maxRequests isteğe izin verir.
func RateLimit(rdb *redis.Client, scope string, maxRequests int64, window time.Duration, next http.HandlerFunc) http.HandlerFunc {
	isProd := strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "production")
	windowMs := window.Milliseconds()
	if windowMs < 1000 {
		windowMs = 1000
	}

	return func(w http.ResponseWriter, r *http.Request) {
		if rdb == nil {
			if isProd {
				http.Error(w, "Servis geçici olarak kullanılamıyor", http.StatusServiceUnavailable)
				return
			}
			next(w, r)
			return
		}

		ip := getClientIP(r)
		key := fmt.Sprintf("ratelimit:%s:%s", scope, ip)

		count, err := rateLimitScript.Run(r.Context(), rdb, []string{key}, windowMs).Int64()
		if err != nil {
			log.Printf("⚠️ RateLimit Redis hatası (%s): %v", scope, err)
			http.Error(w, "Hız kontrolü yapılamadı", http.StatusInternalServerError)
			return
		}

		if count > maxRequests {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Retry-After", fmt.Sprintf("%d", int(window.Seconds())))
			w.WriteHeader(http.StatusTooManyRequests)
			w.Write([]byte(`{"error":"Çok fazla istek gönderildi. Lütfen biraz bekleyin."}`))
			return
		}

		next(w, r)
	}
}
