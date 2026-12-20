<a id="english"></a>
# BiBütçe

> 🇹🇷 **Türkçe dokümantasyon için [buraya tıklayın](#turkce)** veya aşağıya kaydırın.

A personal and corporate budget tracking, category limit, and expense management web application built with Go, PostgreSQL, Redis, and RabbitMQ.

## Features

- **Authentication & Sessions:** Individual and corporate registration, email verification, password reset, and Redis-backed **HttpOnly / Secure Cookie** session management (JWT-less).
- **Transactions & Balance Tracking:** Create, list, and delete income/expense records with per-user balance summaries.
- **Category Limits & Async Alerts:** Category-based spending limits with asynchronous background notifications (`budget_alerts`) powered by RabbitMQ and a dedicated Go worker.
- **Recurring Income & Expenses:** Schedule and manage repeating financial entries.
- **Excel Export:** Quota-controlled `.xlsx` transaction reporting.
- **Security Hardening:** Redis-based rate limiting, CSP and security headers, `bcrypt` password hashing, request body size limits, and static directory listing protection.

## Tech Stack

| Layer | Technologies |
| :--- | :--- |
| **Backend** | Go (`1.27+`, `net/http`), API + Worker architecture |
| **Database** | PostgreSQL |
| **Cache & Sessions** | Redis (`go-redis/v9`) |
| **Message Queue** | RabbitMQ (`amqp091-go`) |
| **Frontend** | HTML, CSS, JavaScript (`web/`) |
| **Infrastructure** | Docker, Docker Compose, Nginx, Let's Encrypt |

## Project Structure

```text
butce-takip/
├── cmd/
│   ├── api/            # HTTP server and API routes
│   └── worker/         # RabbitMQ consumer (budget alerts)
├── internal/
│   ├── config/         # .env loader and configuration
│   ├── handlers/       # API and page handlers
│   └── middleware/     # Auth, rate limiting, and security headers
├── web/                # HTML templates and static assets (web/static/)
├── Dockerfile
├── docker-compose.yml       # Local development dependencies
├── docker-compose.prod.yml  # Production stack (API + Worker + DB + Redis + RabbitMQ)
└── .env.example
```

## Prerequisites

- **Docker** and **Docker Compose**
- **Go 1.27+** *(only required if running or building locally outside Docker)*

## Environment Variables

Copy the template file before starting:

```bash
cp .env.example .env
```

Key variables in `.env`:

| Variable | Description | Local Example | Production (Docker) Example |
| :--- | :--- | :--- | :--- |
| `APP_ENV` | Runtime mode (`development` / `production`) | `development` | `production` |
| `PORT` | API listening port | `:8080` | `:8080` |
| `DB_URL` | PostgreSQL connection string | `postgres://...@localhost:5432/bibutce?sslmode=disable` | `postgres://...@postgres:5432/bibutce?sslmode=disable` |
| `REDIS_ADDR` | Redis server address | `localhost:6379` | `redis:6379` |
| `REDIS_PASSWORD` | Redis password *(optional locally)* | *(empty)* | `STRONG_PASSWORD` |
| `RABBITMQ_URL` | RabbitMQ AMQP URI | `amqp://guest:guest@localhost:5672/` | `amqp://bibutce_mq:STRONG_PASSWORD@rabbitmq:5672/` |
| `SMTP_*` | Email verification and alert settings | Your SMTP credentials | Your SMTP credentials (`SMTP_INSECURE_TLS=false`) |
| `TRUST_CLOUDFLARE` | Set `true` behind Cloudflare proxy | `false` | `true` or `false` |

> **Note:** When `APP_ENV=production`, a live Redis connection is mandatory so sessions and rate limiting cannot silently fail.

## Local Setup (Development)

1. Clone the repository and create your `.env` file:
   ```bash
   git clone [https://github.com/Leo4Bey/budget-tracker.git](https://github.com/Leo4Bey/budget-tracker.git)
   cd butce-takip
   cp .env.example .env
   ```

2. Start the required services (PostgreSQL, Redis, RabbitMQ):
   ```bash
   docker compose up -d
   ```

3. Run the API and Worker in two separate terminals:
   ```bash
   # Terminal 1 - API
   go run ./cmd/api

   # Terminal 2 - Worker
   go run ./cmd/worker
   ```

4. Open `http://localhost:8080` in your browser. The health endpoint `http://localhost:8080/health` returns `{"status":"ok"}`.

## Production Deployment (Docker Compose)

1. Clone the repository on your server and initialize `.env`:
   ```bash
   git clone [https://github.com/Leo4Bey/budget-tracker.git](https://github.com/Leo4Bey/budget-tracker.git)
   cd butce-takip
   cp .env.example .env
   chmod 600 .env
   ```

2. Generate URL-safe random passwords for `PG_PASSWORD`, `REDIS_PASSWORD`, and `RABBITMQ_PASSWORD`, and match them inside `DB_URL` and `RABBITMQ_URL`:
   ```bash
   openssl rand -hex 24
   ```

3. Build and start the full stack in detached mode:
   ```bash
   docker compose -f docker-compose.prod.yml up -d --build
   ```

4. Verify container health and the API endpoint:
   ```bash
   docker compose -f docker-compose.prod.yml ps
   curl -s [http://127.0.0.1:8080/health](http://127.0.0.1:8080/health)
   ```

5. In production, the API binds only to `127.0.0.1:8080`. Place **Nginx + Certbot (Let's Encrypt)** in front of it for HTTPS and public routing.

## Key API Endpoints

| Group | Endpoints |
| :--- | :--- |
| **System** | `GET /health` |
| **Auth & Account** | `POST /api/register/individual`, `POST /api/register/corporate`, `POST /api/login`, `POST /api/logout`, `GET /api/profile` |
| **Verification & Password** | `POST /api/verify-email`, `POST /api/resend-verification`, `POST /api/forgot-password`, `POST /api/reset-password` |
| **Transactions & Summary** | `GET / POST /api/transactions`, `DELETE /api/transactions/{id}`, `GET /api/summary/{user_id}` |
| **Excel Export** | `GET /api/transactions/export-quota`, `GET /api/transactions/export` |
| **Category Limits** | `GET / POST /api/limits`, `DELETE /api/limits/{id}` |
| **Recurring Entries** | `GET / POST /api/recurring`, `DELETE /api/recurring/{id}` |

## Security & Verification Commands

Run the following checks after making code changes:

```bash
go build ./...
go vet ./...
govulncheck ./...
```

---

<a id="turkce"></a>
## 🇹🇷 Türkçe Dokümantasyon

> 🇬🇧 **[Back to English](#english)**

Go, PostgreSQL, Redis ve RabbitMQ ile geliştirilmiş; bireysel ve kurumsal kullanıma uygun gelir-gider takip, kategori limiti ve bütçe yönetim uygulaması.

### Özellikler

- **Kimlik Doğrulama & Oturum:** Bireysel ve kurumsal kayıt, e-posta doğrulama, şifre sıfırlama ve Redis destekli **HttpOnly / Secure Cookie** oturum yönetimi (JWT kullanmadan).
- **İşlem & Bakiye Takibi:** Gelir/gider ekleme, listeleme, silme ve kullanıcı bazlı bakiye özeti.
- **Kategori Limitleri & Asenkron Uyarılar:** Kategori bazlı harcama limitleri ve limit aşımında RabbitMQ + Worker üzerinden arka plan bildirimleri (`budget_alerts`).
- **Düzenli Gelir & Giderler:** Tekrarlayan ödemelerin ve gelirlerin planlanması.
- **Excel Raporlama:** Kota kontrollü `.xlsx` işlem dışa aktarma.
- **Güvenlik Katmanı:** Redis tabanlı rate limiting, CSP ve güvenlik başlıkları, `bcrypt` parola hashleme, istek gövdesi boyut sınırı ve dizin listeleme koruması.

### Teknoloji Yığını

| Katman | Teknolojiler |
| :--- | :--- |
| **Backend** | Go (`1.27+`, `net/http`), API + Worker mimarisi |
| **Veritabanı** | PostgreSQL |
| **Önbellek & Oturum** | Redis (`go-redis/v9`) |
| **Mesaj Kuyruğu** | RabbitMQ (`amqp091-go`) |
| **Frontend** | HTML, CSS, JavaScript (`web/`) |
| **Altyapı & Dağıtım** | Docker, Docker Compose, Nginx, Let's Encrypt |

### Gereksinimler

- **Docker** ve **Docker Compose**
- **Go 1.27+** *(yalnızca yerelde Docker olmadan derleme/geliştirme yapacaksanız)*

### Ortam Değişkenleri

Kuruluma başlamadan önce örnek dosyayı kopyalayın:

```bash
cp .env.example .env
```

`.env` içindeki temel değişkenler:

| Değişken | Açıklama | Yerel Örnek | Canlı (Docker) Örnek |
| :--- | :--- | :--- | :--- |
| `APP_ENV` | Çalışma ortamı (`development` / `production`) | `development` | `production` |
| `PORT` | API dinleme portu | `:8080` | `:8080` |
| `DB_URL` | PostgreSQL bağlantı adresi | `postgres://...@localhost:5432/bibutce?sslmode=disable` | `postgres://...@postgres:5432/bibutce?sslmode=disable` |
| `REDIS_ADDR` | Redis sunucu adresi | `localhost:6379` | `redis:6379` |
| `REDIS_PASSWORD` | Redis şifresi *(yerelde boş bırakılabilir)* | *(boş)* | `GUCLU_SIFRE` |
| `RABBITMQ_URL` | RabbitMQ bağlantı adresi | `amqp://guest:guest@localhost:5672/` | `amqp://bibutce_mq:GUCLU_SIFRE@rabbitmq:5672/` |
| `SMTP_*` | E-posta doğrulama ve bildirim ayarları | SMTP bilgileriniz | SMTP bilgileriniz (`SMTP_INSECURE_TLS=false`) |
| `TRUST_CLOUDFLARE` | Cloudflare proxy arkasındaysa `true` | `false` | `true` veya `false` |

> **Not:** `APP_ENV=production` modunda oturum ve rate limit güvenliği için Redis bağlantısı zorunludur.

### Yerel Kurulum (Geliştirme)

1. Depoyu klonlayın ve `.env` dosyasını oluşturun:
   ```bash
   git clone [https://github.com/Leo4Bey/budget-tracker.git](https://github.com/Leo4Bey/budget-tracker.git)
   cd butce-takip
   cp .env.example .env
   ```

2. Bağımlı servisleri (PostgreSQL, Redis, RabbitMQ) başlatın:
   ```bash
   docker compose up -d
   ```

3. API ve Worker servislerini iki ayrı terminalde çalıştırın:
   ```bash
   # Terminal 1 - API
   go run ./cmd/api

   # Terminal 2 - Worker
   go run ./cmd/worker
   ```

4. Tarayıcıdan `http://localhost:8080` adresini açın. Sağlık kontrolü için `http://localhost:8080/health` ucu `{"status":"ok"}` döner.

### Canlı Ortam Kurulumu (Docker Compose)

1. Sunucuda projeyi klonlayıp `.env` dosyasını oluşturun:
   ```bash
   git clone [https://github.com/Leo4Bey/budget-tracker.git](https://github.com/Leo4Bey/budget-tracker.git)
   cd butce-takip
   cp .env.example .env
   chmod 600 .env
   ```

2. `.env` içindeki `PG_PASSWORD`, `REDIS_PASSWORD` ve `RABBITMQ_PASSWORD` için URL karakter hatası çıkarmayan rastgele şifreler üretin ve `DB_URL` / `RABBITMQ_URL` satırlarıyla eşleştirin:
   ```bash
   openssl rand -hex 24
   ```

3. Tüm servisleri derleyip arka planda başlatın:
   ```bash
   docker compose -f docker-compose.prod.yml up -d --build
   ```

4. Durumu ve sağlık ucunu doğrulayın:
   ```bash
   docker compose -f docker-compose.prod.yml ps
   curl -s [http://127.0.0.1:8080/health](http://127.0.0.1:8080/health)
   ```

5. Üretimde API yalnızca `127.0.0.1:8080` üzerinde dinler; dış erişim ve HTTPS için önüne **Nginx + Certbot (Let's Encrypt)** reverse proxy konumlandırın.

### Temel API Uçları

| Grup | Uçlar |
| :--- | :--- |
| **Sistem** | `GET /health` |
| **Kimlik & Hesap** | `POST /api/register/individual`, `POST /api/register/corporate`, `POST /api/login`, `POST /api/logout`, `GET /api/profile` |
| **Doğrulama & Şifre** | `POST /api/verify-email`, `POST /api/resend-verification`, `POST /api/forgot-password`, `POST /api/reset-password` |
| **İşlemler & Özet** | `GET / POST /api/transactions`, `DELETE /api/transactions/{id}`, `GET /api/summary/{user_id}` |
| **Excel Dışa Aktarma** | `GET /api/transactions/export-quota`, `GET /api/transactions/export` |
| **Kategori Limitleri** | `GET / POST /api/limits`, `DELETE /api/limits/{id}` |
| **Düzenli Gelir/Gider** | `GET / POST /api/recurring`, `DELETE /api/recurring/{id}` |

### Güvenlik ve Doğrulama Komutları

Değişikliklerden sonra derleme, statik analiz ve bağımlılık zafiyet taraması için:

```bash
go build ./...
go vet ./...
govulncheck ./...
```
