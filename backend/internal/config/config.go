// Package config reads the server settings from environment variables.
// The names match docker-compose.yml and .env.example.
package config

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"time"

	"github.com/go-sql-driver/mysql"
)

type Config struct {
	Port string
	// PublicBaseURL is the storefront's address (PUBLIC_BASE_URL, default
	// http://localhost:5173): the return URL after paying and the download links.
	PublicBaseURL string
	DB            DB
	Auth          Auth
	Storage       Storage
	Xsolla        Xsolla
	Delivery      Delivery
}

// Delivery configures what a buyer gets after paying: download links and the email.
type Delivery struct {
	// Secret signs download tokens (DOWNLOAD_SECRET). Keep it stable: links are
	// computed from it again for the order page and the email. Empty: main makes
	// a random one at startup, so those links break on restart.
	Secret string
	// TTL is how long a download link works after payment (DOWNLOAD_TTL, default 168h).
	TTL time.Duration
	// MaxDownloads is how often one link can be used (DOWNLOAD_MAX, default 5).
	MaxDownloads int32
	// SMTP sends the delivery email. Host empty: the email is only logged.
	SMTP SMTP
}

// SMTP is the mail server for delivery emails (Mailpit in development).
type SMTP struct {
	Host     string // SMTP_HOST
	Port     string // SMTP_PORT, default 1025 (Mailpit)
	User     string // SMTP_USER; empty sends without auth
	Password string // SMTP_PASSWORD
	From     string // MAIL_FROM, default shop@localhost
}

// Xsolla configures payments (Pay Station through the Catalog API, as a guest).
// It needs no credentials: by default it uses Xsolla's public demo project.
type Xsolla struct {
	// ProjectID is the Xsolla project (XSOLLA_PROJECT_ID, default the demo project
	// 44056). Set it to an empty value to run without checkout (checkout answers 503).
	ProjectID string
	// Sandbox opens the sandbox Pay Station: test cards, no real money
	// (XSOLLA_SANDBOX, default true).
	Sandbox bool
	// APIURL is the Catalog API base (XSOLLA_API_URL, default https://store.xsolla.com/api).
	APIURL string
}

// Storage configures uploads.
type Storage struct {
	// Dir is where uploads are kept (STORAGE_DIR, default ./storage).
	Dir string
	// MaxFileBytes caps a product file upload (MAX_FILE_MB, default 512).
	MaxFileBytes int64
	// MaxImageBytes caps a preview image upload (MAX_IMAGE_MB, default 10).
	MaxImageBytes int64
}

// Auth configures the admin session cookie.
type Auth struct {
	// SessionTTL is how long a login stays valid (ADMIN_SESSION_TTL, e.g. "12h").
	SessionTTL time.Duration
	// CookieSecure sets the Secure flag; turn on behind HTTPS (COOKIE_SECURE=true).
	CookieSecure bool
}

type DB struct {
	Host     string
	Port     string
	Name     string
	User     string
	Password string
}

// Load reads the config from the environment, with local-dev defaults.
func Load() (Config, error) {
	c := Config{
		Port:          envOr("PORT", "8080"),
		PublicBaseURL: envOr("PUBLIC_BASE_URL", "http://localhost:5173"),
		DB: DB{
			Host:     envOr("DB_HOST", "127.0.0.1"),
			Port:     envOr("DB_PORT", "3306"),
			Name:     envOr("DB_NAME", "webshop_db"),
			User:     os.Getenv("DB_USER"),
			Password: os.Getenv("DB_PASSWORD"),
		},
		Auth: Auth{SessionTTL: 12 * time.Hour},
		Storage: Storage{
			Dir:           envOr("STORAGE_DIR", "storage"),
			MaxFileBytes:  512 << 20,
			MaxImageBytes: 10 << 20,
		},
		Xsolla: Xsolla{
			ProjectID: "44056",
			Sandbox:   true,
			APIURL:    envOr("XSOLLA_API_URL", "https://store.xsolla.com/api"),
		},
		Delivery: Delivery{
			Secret:       os.Getenv("DOWNLOAD_SECRET"),
			TTL:          7 * 24 * time.Hour,
			MaxDownloads: 5,
			SMTP: SMTP{
				Host:     os.Getenv("SMTP_HOST"),
				Port:     envOr("SMTP_PORT", "1025"),
				User:     os.Getenv("SMTP_USER"),
				Password: os.Getenv("SMTP_PASSWORD"),
				From:     envOr("MAIL_FROM", "shop@localhost"),
			},
		},
	}
	for key, dst := range map[string]*int64{"MAX_FILE_MB": &c.Storage.MaxFileBytes, "MAX_IMAGE_MB": &c.Storage.MaxImageBytes} {
		if v := os.Getenv(key); v != "" {
			mb, err := strconv.ParseInt(v, 10, 64)
			if err != nil || mb <= 0 {
				return c, fmt.Errorf("%s: want a positive number of megabytes, got %q", key, v)
			}
			*dst = mb << 20
		}
	}
	if v := os.Getenv("ADMIN_SESSION_TTL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return c, fmt.Errorf("ADMIN_SESSION_TTL: want a positive duration like 12h, got %q", v)
		}
		c.Auth.SessionTTL = d
	}
	if v := os.Getenv("DOWNLOAD_TTL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return c, fmt.Errorf("DOWNLOAD_TTL: want a positive duration like 168h, got %q", v)
		}
		c.Delivery.TTL = d
	}
	if v := os.Getenv("DOWNLOAD_MAX"); v != "" {
		n, err := strconv.ParseInt(v, 10, 32)
		if err != nil || n <= 0 {
			return c, fmt.Errorf("DOWNLOAD_MAX: want a positive number, got %q", v)
		}
		c.Delivery.MaxDownloads = int32(n)
	}
	if v := os.Getenv("COOKIE_SECURE"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return c, fmt.Errorf("COOKIE_SECURE: want true or false, got %q", v)
		}
		c.Auth.CookieSecure = b
	}
	if v, ok := os.LookupEnv("XSOLLA_PROJECT_ID"); ok {
		c.Xsolla.ProjectID = v // "" turns checkout off
	}
	if v := os.Getenv("XSOLLA_SANDBOX"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return c, fmt.Errorf("XSOLLA_SANDBOX: want true or false, got %q", v)
		}
		c.Xsolla.Sandbox = b
	}
	if c.DB.User == "" {
		return c, errors.New("DB_USER is not set (load .env first: set -a; . ../.env; set +a)")
	}
	return c, nil
}

// DSN returns the go-sql-driver/mysql connection string. The session runs in UTC,
// so time.Time values (always UTC) are written and read back without a shift.
// InterpolateParams sends each query with its arguments in one round trip instead
// of prepare, execute and close; it is safe with utf8mb4.
func (d DB) DSN() string {
	cfg := mysql.NewConfig()
	cfg.User = d.User
	cfg.Passwd = d.Password
	cfg.Net = "tcp"
	cfg.Addr = net.JoinHostPort(d.Host, d.Port)
	cfg.DBName = d.Name
	cfg.ParseTime = true
	cfg.Loc = time.UTC
	cfg.InterpolateParams = true
	cfg.Params = map[string]string{"time_zone": "'+00:00'"}
	return cfg.FormatDSN()
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
