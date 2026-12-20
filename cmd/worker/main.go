package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"butce-takip/internal/config"
	"butce-takip/internal/models"

	_ "github.com/lib/pq"
	amqp "github.com/rabbitmq/amqp091-go"
)

func appLocation() *time.Location {
	loc, err := time.LoadLocation("Europe/Istanbul")
	if err != nil {
		return time.FixedZone("TRT", 3*3600)
	}
	return loc
}

func main() {
	if err := config.LoadEnv(".env"); err != nil {
		log.Println("Uyarı: .env dosyası bulunamadı, ortam değişkenleri kullanılıyor.")
	}

	// 1. PostgreSQL Bağlantısı
	db, err := sql.Open("postgres", os.Getenv("DB_URL"))
	if err != nil {
		log.Fatal("PostgreSQL bağlantısı açılamadı:", err)
	}
	if err := db.Ping(); err != nil {
		log.Fatal("PostgreSQL ping başarısız:", err)
	}
	defer db.Close()
	fmt.Println("[+] Worker PostgreSQL bağlantısı başarılı!")

	// 2. RabbitMQ Bağlantısı
	conn, err := amqp.Dial(os.Getenv("RABBITMQ_URL"))
	if err != nil {
		log.Fatal("RabbitMQ bağlantısı başarısız:", err)
	}
	defer conn.Close()

	ch, err := conn.Channel()
	if err != nil {
		log.Fatal("RabbitMQ kanalı açılamadı:", err)
	}
	defer ch.Close()

	q, err := ch.QueueDeclare("budget_alerts", true, false, false, false, nil)
	if err != nil {
		log.Fatal("Kuyruk tanımlanamadı:", err)
	}

	if err := ch.Qos(1, 0, false); err != nil {
		log.Fatal("QoS ayarlanamadı:", err)
	}

	msgs, err := ch.Consume(q.Name, "", false, false, false, false, nil)
	if err != nil {
		log.Fatal("Kuyruk dinlenemedi:", err)
	}

	connClosed := conn.NotifyClose(make(chan *amqp.Error, 1))
	chClosed := ch.NotifyClose(make(chan *amqp.Error, 1))
	workerDone := make(chan struct{})

	fmt.Println("📡 Worker 'budget_alerts' kuyruğunu dinliyor...")

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	go func() {
		defer close(workerDone)
		for d := range msgs {
			var tx models.TransactionRequest
			if err := json.Unmarshal(d.Body, &tx); err != nil {
				log.Printf("[-] Geçersiz mesaj formatı: %v\n", err)
				_ = d.Nack(false, false)
				continue
			}

			if tx.Type == "EXPENSE" {
				checkCategoryLimit(db, tx)
			}

			_ = d.Ack(false)
		}
	}()

	select {
	case <-stop:
		fmt.Println("\n[!] Worker güvenli şekilde kapatılıyor...")
	case err := <-connClosed:
		log.Fatalf("❌ RabbitMQ bağlantısı koptu, konteyner yeniden başlatılacak: %v", err)
	case err := <-chClosed:
		log.Fatalf("❌ RabbitMQ kanalı kapandı, konteyner yeniden başlatılacak: %v", err)
	case <-workerDone:
		log.Fatal("❌ Mesaj dinleme kanalı beklenmedik şekilde kapandı.")
	}
}

func checkCategoryLimit(db *sql.DB, tx models.TransactionRequest) {
	var monthlyLimit float64
	err := db.QueryRow(
		`SELECT monthly_limit FROM category_limits WHERE user_id = $1 AND LOWER(category) = LOWER($2)`,
		tx.UserID, tx.Category,
	).Scan(&monthlyLimit)

	if err == sql.ErrNoRows {
		return
	} else if err != nil {
		log.Printf("[-] Limit sorgu hatası (user=%d, cat=%s): %v\n", tx.UserID, tx.Category, err)
		return
	}

	if monthlyLimit <= 0 {
		return
	}

	now := time.Now().In(appLocation())
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	monthEnd := monthStart.AddDate(0, 1, 0)

	var totalSpent float64
	err = db.QueryRow(`
		SELECT COALESCE(SUM(amount), 0)
		FROM transactions
		WHERE user_id = $1
		  AND type = 'EXPENSE'
		  AND LOWER(category) = LOWER($2)
		  AND created_at >= $3 AND created_at < $4`,
		tx.UserID, tx.Category, monthStart, monthEnd,
	).Scan(&totalSpent)

	if err != nil {
		log.Printf("[-] Harcama toplamı alınamadı: %v\n", err)
		return
	}

	pct := (totalSpent / monthlyLimit) * 100

	switch {
	case pct >= 100:
		log.Printf("🚨 [AŞIM - EXCEEDED] Kullanıcı #%d | Kategori: %s | Harcanan: %.2f TL / Limit: %.2f TL (%%%.1f) | Son İşlem: %s\n",
			tx.UserID, tx.Category, totalSpent, monthlyLimit, pct, tx.Title)
	case pct >= 80:
		log.Printf("⚠️  [UYARI - WARNING] Kullanıcı #%d | Kategori: %s | Harcanan: %.2f TL / Limit: %.2f TL (%%%.1f) | Son İşlem: %s\n",
			tx.UserID, tx.Category, totalSpent, monthlyLimit, pct, tx.Title)
	default:
		log.Printf("ℹ️  [NORMAL] Kullanıcı #%d | Kategori: %s | %%%.1f kullanımda (%.2f / %.2f TL)\n",
			tx.UserID, tx.Category, pct, totalSpent, monthlyLimit)
	}
}
