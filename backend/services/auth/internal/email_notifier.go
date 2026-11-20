package auth

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/smtp"
	"os"
	"strings"
)

// SMTPConfig holds the SMTP connection parameters read from environment
// variables. All fields default to empty; a missing SMTP_HOST disables email
// delivery and falls back to the log-only notifier.
type SMTPConfig struct {
	Host        string
	Port        int
	User        string
	Password    string
	FromAddress string
	FromName    string
}

// SMTPConfigFromEnv reads SMTP_* environment variables.
func SMTPConfigFromEnv() SMTPConfig {
	port := 587
	if p := os.Getenv("SMTP_PORT"); p != "" {
		fmt.Sscanf(p, "%d", &port)
	}
	return SMTPConfig{
		Host:        os.Getenv("SMTP_HOST"),
		Port:        port,
		User:        os.Getenv("SMTP_USER"),
		Password:    os.Getenv("SMTP_PASSWORD"),
		FromAddress: orDefault(os.Getenv("SMTP_FROM_ADDRESS"), "noreply@example.com"),
		FromName:    orDefault(os.Getenv("SMTP_FROM_NAME"), "BDS Platform"),
	}
}

func orDefault(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

// NewAuthNotifier returns an SMTPNotifier when SMTP_HOST is configured, or a
// LogNotifier for dev environments where no mail server is available.
func NewAuthNotifier(cfg SMTPConfig, webBase string, log *slog.Logger) Notifier {
	if cfg.Host == "" {
		log.Warn("SMTP_HOST not set; auth tokens will be logged at INFO (dev mode only)")
		return &LogNotifier{log: log, webBase: webBase}
	}
	return &SMTPNotifier{cfg: cfg, webBase: webBase, log: log}
}

// LogNotifier logs the one-time token link at INFO. For development only.
type LogNotifier struct {
	log     *slog.Logger
	webBase string
}

func (n *LogNotifier) DeliverToken(_ context.Context, d TokenDelivery) {
	url := tokenURL(n.webBase, d.Purpose, d.Token)
	n.log.Info("auth token (dev mode – not sent via email)",
		"purpose", d.Purpose,
		"user_id", d.UserID,
		"email", d.Email,
		"url", url,
	)
}

// SMTPNotifier delivers one-time tokens via transactional email.
type SMTPNotifier struct {
	cfg     SMTPConfig
	webBase string
	log     *slog.Logger
}

func (n *SMTPNotifier) DeliverToken(ctx context.Context, d TokenDelivery) {
	url := tokenURL(n.webBase, d.Purpose, d.Token)
	subject, body := emailContent(d.Purpose, url)

	from := n.cfg.FromAddress
	if n.cfg.FromName != "" {
		from = fmt.Sprintf("%s <%s>", n.cfg.FromName, n.cfg.FromAddress)
	}

	var buf bytes.Buffer
	buf.WriteString(fmt.Sprintf("From: %s\r\n", from))
	buf.WriteString(fmt.Sprintf("To: %s\r\n", d.Email))
	buf.WriteString(fmt.Sprintf("Subject: %s\r\n", subject))
	buf.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n")
	buf.WriteString(body)

	addr := fmt.Sprintf("%s:%d", n.cfg.Host, n.cfg.Port)
	var auth smtp.Auth
	if n.cfg.User != "" {
		auth = smtp.PlainAuth("", n.cfg.User, n.cfg.Password, n.cfg.Host)
	}
	if err := smtp.SendMail(addr, auth, n.cfg.FromAddress, []string{d.Email}, buf.Bytes()); err != nil {
		n.log.Error("failed to send auth email",
			"purpose", d.Purpose, "user_id", d.UserID, "error", err)
		// Log the URL as a last resort so the user isn't silently blocked.
		n.log.Warn("falling back to log delivery", "purpose", d.Purpose, "url", url)
	}
}

// tokenURL builds the frontend URL the user should visit to consume the token.
func tokenURL(webBase, purpose, token string) string {
	base := strings.TrimRight(webBase, "/")
	switch purpose {
	case PurposePasswordResetMsg:
		return fmt.Sprintf("%s/reset-password?token=%s", base, token)
	case PurposeEmailVerification:
		return fmt.Sprintf("%s/verify-email?token=%s", base, token)
	default:
		return fmt.Sprintf("%s/auth/callback?purpose=%s&token=%s", base, purpose, token)
	}
}

// emailContent returns a subject and plain-text body for the given purpose.
func emailContent(purpose, url string) (subject, body string) {
	switch purpose {
	case PurposePasswordResetMsg:
		return "Reset your BDS Platform password",
			fmt.Sprintf("You requested a password reset.\n\nClick the link below to set a new password (expires in 1 hour):\n%s\n\nIf you did not request this, ignore this email.", url)
	case PurposeEmailVerification:
		return "Verify your BDS Platform email address",
			fmt.Sprintf("Welcome to BDS Platform!\n\nPlease verify your email address by visiting:\n%s\n\nThis link expires in 24 hours.", url)
	default:
		return "BDS Platform notification",
			fmt.Sprintf("Your one-time link:\n%s", url)
	}
}
