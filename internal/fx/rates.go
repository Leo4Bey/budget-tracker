package fx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

var allowedCurrencies = map[string]bool{
	"TRY": true,
	"EUR": true,
	"USD": true,
	"GBP": true,
}

type frankfurterResponse struct {
	Rates map[string]float64 `json:"rates"`
}

var httpClient = &http.Client{Timeout: 5 * time.Second}

func NormalizeCurrency(c string) (string, error) {
	c = strings.ToUpper(strings.TrimSpace(c))
	if c == "" {
		return "TRY", nil
	}
	if !allowedCurrencies[c] {
		return "", fmt.Errorf("desteklenmeyen para birimi: %s (TRY, EUR, USD, GBP desteklenir)", c)
	}
	return c, nil
}

// GetRateToTRY verilen para biriminin 1 biriminin TL karşılığını döner.
func GetRateToTRY(ctx context.Context, rdb *redis.Client, currency string) (float64, error) {
	if currency == "TRY" {
		return 1.0, nil
	}

	cacheKey := "fx:" + currency + ":TRY"
	staleKey := "fx:stale:" + currency + ":TRY"

	// 1. Önce güncel Redis önbelleğine bak
	if rdb != nil {
		if val, err := rdb.Get(ctx, cacheKey).Result(); err == nil {
			if rate, parseErr := strconv.ParseFloat(val, 64); parseErr == nil && rate > 0 {
				return rate, nil
			}
		}
	}

	// 2. Frankfurter API'den çek
	rate, fetchErr := fetchFromFrankfurter(ctx, currency)
	if fetchErr != nil {
		// Dış servis anlık erişilemezse son 24 saatteki yedek kura dön
		if rdb != nil {
			if val, err := rdb.Get(ctx, staleKey).Result(); err == nil {
				if fallbackRate, parseErr := strconv.ParseFloat(val, 64); parseErr == nil && fallbackRate > 0 {
					return fallbackRate, nil
				}
			}
		}
		return 0, fetchErr
	}

	// 3. Redis'e hem 30 dk aktif hem 24 saat yedek olarak yaz
	if rdb != nil {
		rateStr := strconv.FormatFloat(rate, 'f', 6, 64)
		_ = rdb.Set(ctx, cacheKey, rateStr, 30*time.Minute).Err()
		_ = rdb.Set(ctx, staleKey, rateStr, 24*time.Hour).Err()
	}

	return rate, nil
}

func fetchFromFrankfurter(ctx context.Context, currency string) (float64, error) {
	url := fmt.Sprintf("https://api.frankfurter.dev/v1/latest?base=%s&symbols=TRY", currency)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("kur servisine ulaşılamadı: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("kur servisi beklenmeyen durum kodu döndü: %d", resp.StatusCode)
	}

	var data frankfurterResponse
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return 0, fmt.Errorf("kur yanıtı okunamadı: %w", err)
	}

	rate, ok := data.Rates["TRY"]
	if !ok || rate <= 0 {
		return 0, errors.New("geçersiz kur değeri")
	}

	return rate, nil
}
