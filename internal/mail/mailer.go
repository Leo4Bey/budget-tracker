package mail

import (
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"mime"
	"net"
	netmail "net/mail"
	"net/smtp"
	"os"
	"strings"
	"time"
)

func generateMessageID(fromAddr, fallbackHost string) string {
	domain := fallbackHost
	if parts := strings.SplitN(fromAddr, "@", 2); len(parts) == 2 && strings.TrimSpace(parts[1]) != "" {
		domain = strings.TrimSpace(parts[1])
	}
	if domain == "" {
		domain = "localhost"
	}

	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return fmt.Sprintf("<%d.%s@%s>", time.Now().UnixNano(), hex.EncodeToString(b), domain)
}

func formatFromHeader(rawFrom, fallbackEmail string) string {
	val := strings.TrimSpace(rawFrom)
	if val == "" {
		val = fallbackEmail
	}
	if parsed, err := netmail.ParseAddress(val); err == nil {
		return parsed.String()
	}
	return strings.NewReplacer("\r", "", "\n", "").Replace(val)
}

func sendHTML(toEmail, subject, htmlBody, devNote string) error {
	if strings.ContainsAny(toEmail, "\r\n") {
		return errors.New("geçersiz alıcı e-posta adresi")
	}

	isProd := strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "production")
	host := strings.TrimSpace(os.Getenv("SMTP_HOST"))
	port := strings.TrimSpace(os.Getenv("SMTP_PORT"))
	user := strings.TrimSpace(os.Getenv("SMTP_USER"))
	pass := strings.TrimSpace(os.Getenv("SMTP_PASS"))
	fromHeader := strings.TrimSpace(os.Getenv("SMTP_FROM"))
	insecureTLS := strings.EqualFold(strings.TrimSpace(os.Getenv("SMTP_INSECURE_TLS")), "true")

	if host == "" || user == "" || pass == "" {
		if isProd {
			return errors.New("canlı ortamda SMTP ayarları (SMTP_HOST, SMTP_USER, SMTP_PASS) zorunludur")
		}
		log.Printf("📧 [DEV MAIL] Alıcı: %s | %s\n", toEmail, devNote)
		return nil
	}

	if isProd && insecureTLS {
		log.Println("⚠️ Uyarı: Canlı ortamda SMTP_INSECURE_TLS yok sayıldı, TLS sertifika doğrulaması aktif.")
		insecureTLS = false
	}

	if port == "" {
		port = "465"
	}

	cleanSubject := strings.NewReplacer("\r", "", "\n", "").Replace(subject)
	encodedSubject := mime.QEncoding.Encode("utf-8", cleanSubject)
	formattedFrom := formatFromHeader(fromHeader, user)
	msgID := generateMessageID(user, host)
	dateHeader := time.Now().UTC().Format(time.RFC1123Z)

	msg := []byte(fmt.Sprintf(
		"From: %s\r\nTo: %s\r\nDate: %s\r\nMessage-ID: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/html; charset=\"utf-8\"\r\n\r\n%s",
		formattedFrom, toEmail, dateHeader, msgID, encodedSubject, htmlBody,
	))

	addr := net.JoinHostPort(host, port)
	auth := smtp.PlainAuth("", user, pass, host)
	tlsConfig := &tls.Config{
		ServerName:         host,
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: insecureTLS,
	}

	dialer := &net.Dialer{Timeout: 8 * time.Second}
	var client *smtp.Client

	if port == "465" {
		conn, err := tls.DialWithDialer(dialer, "tcp", addr, tlsConfig)
		if err != nil {
			return fmt.Errorf("SSL bağlantısı kurulamadı (%s): %w", addr, err)
		}
		_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
		defer conn.Close()

		client, err = smtp.NewClient(conn, host)
		if err != nil {
			return fmt.Errorf("SMTP istemcisi başlatılamadı: %w", err)
		}
	} else {
		conn, err := dialer.Dial("tcp", addr)
		if err != nil {
			return fmt.Errorf("SMTP sunucusuna bağlanılamadı (%s): %w", addr, err)
		}
		_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
		defer conn.Close()

		client, err = smtp.NewClient(conn, host)
		if err != nil {
			return fmt.Errorf("SMTP istemcisi başlatılamadı: %w", err)
		}
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(tlsConfig); err != nil {
				client.Close()
				return fmt.Errorf("STARTTLS başlatılamadı: %w", err)
			}
		}
	}
	defer client.Close()

	if err := client.Auth(auth); err != nil {
		return fmt.Errorf("SMTP kimlik doğrulama hatası: %w", err)
	}
	if err := client.Mail(user); err != nil {
		return err
	}
	if err := client.Rcpt(toEmail); err != nil {
		return err
	}

	w, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return client.Quit()
}

func SendVerificationCode(toEmail, code string) error {
	subject := "BiBütçe - E-posta Doğrulama Kodunuz"
	htmlBody := fmt.Sprintf(`
		<div style="font-family:Arial,sans-serif;max-width:480px;margin:0 auto;padding:24px;border:1px solid #e2e8f0;border-radius:12px;">
			<h2 style="color:#0f766e;margin-top:0;">BiBütçe E-posta Doğrulama</h2>
			<p style="color:#334155;font-size:14px;">Hesabınızı aktifleştirmek için aşağıdaki 6 haneli doğrulama kodunu girin:</p>
			<div style="background:#f0fdfa;border:1px solid #99f6e4;border-radius:8px;padding:16px;text-align:center;margin:20px 0;">
				<span style="font-size:28px;font-weight:700;letter-spacing:6px;color:#0f766e;">%s</span>
			</div>
			<p style="color:#64748b;font-size:12px;margin-bottom:0;">Bu kod 10 dakika boyunca geçerlidir.</p>
		</div>
	`, code)

	return sendHTML(toEmail, subject, htmlBody, "Doğrulama Kodu: "+code)
}

func SendPasswordResetCode(toEmail, code string) error {
	subject := "BiBütçe - Şifre Sıfırlama Kodunuz"
	htmlBody := fmt.Sprintf(`
		<div style="font-family:Arial,sans-serif;max-width:480px;margin:0 auto;padding:24px;border:1px solid #e2e8f0;border-radius:12px;">
			<h2 style="color:#0f766e;margin-top:0;">BiBütçe Şifre Sıfırlama</h2>
			<p style="color:#334155;font-size:14px;">Şifrenizi yenilemek için aşağıdaki 6 haneli kodu girin:</p>
			<div style="background:#f0fdfa;border:1px solid #99f6e4;border-radius:8px;padding:16px;text-align:center;margin:20px 0;">
				<span style="font-size:28px;font-weight:700;letter-spacing:6px;color:#0f766e;">%s</span>
			</div>
			<p style="color:#64748b;font-size:12px;margin-bottom:0;">Bu kod 10 dakika boyunca geçerlidir. Bu talebi siz oluşturmadıysanız bu e-postayı görmezden gelebilirsiniz; şifreniz değişmeyecektir.</p>
		</div>
	`, code)

	return sendHTML(toEmail, subject, htmlBody, "Şifre Sıfırlama Kodu: "+code)
}
