package handlers

import (
	"database/sql"
	"encoding/json"
	"net/http"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/redis/go-redis/v9"
)

type App struct {
	DB          *sql.DB
	RedisClient *redis.Client
	RabbitChan  *amqp.Channel
}

// Tarayıcıdan http://localhost:8080 adresine girildiğinde çalışacak fonksiyon
func (a *App) HomeHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"app":     "BiBütçe Bütçe Takip API",
		"version": "1.0.0",
		"status":  "Çalışıyor 🚀",
	})
}