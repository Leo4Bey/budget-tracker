package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"butce-takip/internal/config"
	"butce-takip/internal/handlers"
	"butce-takip/internal/middleware"

	_ "github.com/lib/pq"
	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/redis/go-redis/v9"
)

// discardResponseWriter, RequireAuth kontrolünün 401 yanıtını istemciye göndermeden
// yalnızca oturumun geçerli olup olmadığını anlamak için kullanılır.
type discardResponseWriter struct {
	header http.Header
}

func (d *discardResponseWriter) Header() http.Header         { return d.header }
func (d *discardResponseWriter) Write(b []byte) (int, error) { return len(b), nil }
func (d *discardResponseWriter) WriteHeader(int)             {}

func main() {
	if err := config.LoadEnv(".env"); err != nil {
		log.Println("Uyarı: .env dosyası bulunamadı, ortam değişkenleri kullanılıyor.")
	}

	appEnv := strings.TrimSpace(os.Getenv("APP_ENV"))
	if appEnv == "" {
		appEnv = "development"
	}
	isProd := strings.EqualFold(appEnv, "production")

	// 1. PostgreSQL
	db, err := sql.Open("postgres", os.Getenv("DB_URL"))
	if err != nil {
		log.Fatal("PostgreSQL bağlantısı açılamadı:", err)
	}
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(10)
	db.SetConnMaxLifetime(5 * time.Minute)

	dbPingCtx, dbCancel := context.WithTimeout(context.Background(), 5*time.Second)
	err = db.PingContext(dbPingCtx)
	dbCancel()
	if err != nil {
		log.Fatal("PostgreSQL ping başarısız:", err)
	}
	defer db.Close()
	fmt.Println("[+] PostgreSQL bağlantısı başarılı!")

	// 2. Redis
	var rdb *redis.Client
	tempRdb := redis.NewClient(&redis.Options{
		Addr:     strings.TrimSpace(os.Getenv("REDIS_ADDR")),
		Password: os.Getenv("REDIS_PASSWORD"),
	})
	redisPingCtx, redisCancel := context.WithTimeout(context.Background(), 5*time.Second)
	err = tempRdb.Ping(redisPingCtx).Err()
	redisCancel()
	if err == nil {
		fmt.Println("[+] Redis bağlantısı başarılı!")
		rdb = tempRdb
		defer rdb.Close()
	} else {
		_ = tempRdb.Close()
		if isProd {
			log.Fatalf("❌ Canlı ortamda Redis bağlantısı zorunludur: %v", err)
		}
		fmt.Printf("[-] Uyarı: Redis çalışmıyor (%v).\n", err)
	}

	// 3. RabbitMQ
	var ch *amqp.Channel
	if rabbitURL := strings.TrimSpace(os.Getenv("RABBITMQ_URL")); rabbitURL != "" {
		if rabbitConn, err := amqp.Dial(rabbitURL); err == nil {
			defer rabbitConn.Close()
			if openedCh, err := rabbitConn.Channel(); err == nil {
				if _, err := openedCh.QueueDeclare("budget_alerts", true, false, false, false, nil); err != nil {
					log.Printf("[-] Uyarı: RabbitMQ kuyruğu tanımlanamadı: %v\n", err)
					_ = openedCh.Close()
				} else {
					ch = openedCh
					defer ch.Close()
					fmt.Println("[+] RabbitMQ bağlantısı başarılı!")
				}
			} else {
				log.Printf("[-] Uyarı: RabbitMQ kanalı açılamadı: %v\n", err)
			}
		} else {
			log.Printf("[-] Uyarı: RabbitMQ çalışmıyor: %v\n", err)
		}
	}

	app := &handlers.App{
		DB:          db,
		RedisClient: rdb,
		RabbitChan:  ch,
	}

	// 4. Rotalar (Endpoints)
	mux := http.NewServeMux()

	// Sağlık Kontrolü (Docker / Nginx monitoring)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})

	// Statik Dosyalar (Dizin listeleme kapalı)
	staticDir := http.Dir("web/static")
	staticFS := http.FileServer(staticDir)
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "" || strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		f, err := staticDir.Open(r.URL.Path)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		stat, statErr := f.Stat()
		_ = f.Close()
		if statErr != nil || stat.IsDir() {
			http.NotFound(w, r)
			return
		}
		staticFS.ServeHTTP(w, r)
	})))

	// Kök adres: oturum geçerliyse /dashboard, değilse /auth yönlendirmesi
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")

		authenticated := false
		checkAuth := middleware.RequireAuth(rdb, func(_ http.ResponseWriter, _ *http.Request) {
			authenticated = true
		})
		checkAuth(&discardResponseWriter{header: make(http.Header)}, r)

		if authenticated {
			http.Redirect(w, r, "/dashboard", http.StatusFound)
			return
		}
		http.Redirect(w, r, "/auth", http.StatusFound)
	})

	mux.HandleFunc("GET /auth", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "web/auth.html")
	})
	mux.HandleFunc("GET /dashboard", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "web/dashboard.html")
	})

	// Kimlik & Kayıt Uçları
	mux.HandleFunc("POST /api/register/individual",
		middleware.RateLimit(rdb, "register_ind", 3, time.Minute, app.RegisterIndividualHandler),
	)
	mux.HandleFunc("POST /api/register/corporate",
		middleware.RateLimit(rdb, "register_corp", 3, time.Minute, app.RegisterCorporateHandler),
	)
	mux.HandleFunc("POST /api/login",
		middleware.RateLimit(rdb, "login", 3, time.Minute, app.LoginHandler),
	)
	mux.HandleFunc("POST /api/logout",
		middleware.RequireAuth(rdb, app.LogoutHandler),
	)

	// Kullanıcı Profili
	mux.HandleFunc("GET /api/profile",
		middleware.RequireAuth(rdb, app.GetProfileHandler),
	)

	// E-posta Doğrulama & Şifre Sıfırlama Uçları
	mux.HandleFunc("POST /api/verify-email",
		middleware.RateLimit(rdb, "verify_email", 5, time.Minute, app.VerifyEmailHandler),
	)
	mux.HandleFunc("POST /api/resend-verification",
		middleware.RateLimit(rdb, "resend_verify", 2, time.Minute, app.ResendVerificationHandler),
	)
	mux.HandleFunc("POST /api/forgot-password",
		middleware.RateLimit(rdb, "forgot_password", 3, time.Minute, app.ForgotPasswordHandler),
	)
	mux.HandleFunc("POST /api/reset-password",
		middleware.RateLimit(rdb, "reset_password", 5, time.Minute, app.ResetPasswordHandler),
	)

	// Excel Dışa Aktarma & Kota Uçları
	mux.HandleFunc("GET /api/transactions/export-quota",
		middleware.RequireAuth(rdb, app.GetExportQuotaHandler),
	)
	mux.HandleFunc("GET /api/transactions/export",
		middleware.RateLimit(rdb, "export_excel", 10, time.Minute,
			middleware.RequireAuth(rdb, app.ExportTransactionsExcelHandler),
		),
	)

	// İşlem & Bakiye Uçları
	mux.HandleFunc("POST /api/transactions",
		middleware.RateLimit(rdb, "create_tx", 20, time.Minute,
			middleware.RequireAuth(rdb, app.CreateTransactionHandler),
		),
	)
	mux.HandleFunc("GET /api/transactions",
		middleware.RateLimit(rdb, "list_tx", 30, time.Minute,
			middleware.RequireAuth(rdb, app.ListTransactionsHandler),
		),
	)
	mux.HandleFunc("DELETE /api/transactions/{id}",
		middleware.RequireAuth(rdb, app.DeleteTransactionHandler),
	)
	mux.HandleFunc("GET /api/summary/{user_id}",
		middleware.RequireAuth(rdb, app.GetBalanceSummaryHandler),
	)

	mux.HandleFunc("GET /api/rates",
		middleware.RateLimit(rdb, "fx_rates", 60, time.Minute,
			middleware.RequireAuth(rdb, app.GetExchangeRateHandler),
		),
	)

	mux.HandleFunc("GET /api/goals",
		middleware.RateLimit(rdb, "goals_list", 60, time.Minute,
			middleware.RequireAuth(rdb, app.ListGoalsHandler),
		),
	)
	mux.HandleFunc("POST /api/goals",
		middleware.RateLimit(rdb, "goals_write", 30, time.Minute,
			middleware.RequireAuth(rdb, app.CreateGoalHandler),
		),
	)
	mux.HandleFunc("POST /api/goals/{id}/contribute",
		middleware.RateLimit(rdb, "goals_write", 30, time.Minute,
			middleware.RequireAuth(rdb, app.ContributeGoalHandler),
		),
	)
	mux.HandleFunc("DELETE /api/goals/{id}",
		middleware.RateLimit(rdb, "goals_write", 30, time.Minute,
			middleware.RequireAuth(rdb, app.DeleteGoalHandler),
		),
	)
	mux.HandleFunc("GET /api/badges",
		middleware.RateLimit(rdb, "badges_list", 60, time.Minute,
			middleware.RequireAuth(rdb, app.GetBadgesHandler),
		),
	)

	// Kategori Limitleri
	mux.HandleFunc("POST /api/limits",
		middleware.RateLimit(rdb, "set_limit", 20, time.Minute,
			middleware.RequireAuth(rdb, app.SetCategoryLimitHandler),
		),
	)
	mux.HandleFunc("GET /api/limits",
		middleware.RequireAuth(rdb, app.GetCategoryLimitsHandler),
	)
	mux.HandleFunc("DELETE /api/limits/{id}",
		middleware.RequireAuth(rdb, app.DeleteCategoryLimitHandler),
	)

	// Düzenli Gelir & Giderler
	mux.HandleFunc("POST /api/recurring",
		middleware.RateLimit(rdb, "create_rec", 20, time.Minute,
			middleware.RequireAuth(rdb, app.CreateRecurringExpenseHandler),
		),
	)
	mux.HandleFunc("GET /api/recurring",
		middleware.RequireAuth(rdb, app.ListRecurringExpensesHandler),
	)
	mux.HandleFunc("DELETE /api/recurring/{id}",
		middleware.RequireAuth(rdb, app.DeleteRecurringExpenseHandler),
	)

	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = ":8080"
	} else if !strings.HasPrefix(port, ":") {
		port = ":" + port
	}

	srv := &http.Server{
		Addr:              port,
		Handler:           middleware.SecurityHeaders(mux),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		fmt.Printf("🚀 Sunucu %s portunda dinleniyor... (ortam: %s)\n", port, appEnv)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("❌ Sunucu başlatılamadı: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, os.Interrupt, syscall.SIGTERM)
	<-quit

	log.Println("⏳ Kapatma sinyali alındı, aktif isteklerin tamamlanması bekleniyor...")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("⚠️ Sunucu zorla kapatıldı: %v\n", err)
	} else {
		log.Println("✅ Aktif istekler tamamlandı, sunucu güvenli şekilde kapatıldı.")
	}
}
