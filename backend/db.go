package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net"
	"os"
	"time"

	"github.com/go-sql-driver/mysql"
)

// openDB connects to MySQL using the DB_* environment variables and waits
// (with a few retries) until the server answers, so a container start-up race
// doesn't kill the API.
func openDB() (*sql.DB, error) {
	cfg := mysql.NewConfig()
	cfg.User = os.Getenv("DB_USER")
	cfg.Passwd = os.Getenv("DB_PASSWORD")
	cfg.Net = "tcp"
	cfg.Addr = net.JoinHostPort(envOr("DB_HOST", "127.0.0.1"), envOr("DB_PORT", "3306"))
	cfg.DBName = envOr("DB_NAME", "webshop_db")
	cfg.ParseTime = true
	cfg.Loc = time.UTC

	if cfg.User == "" {
		return nil, fmt.Errorf("DB_USER is not set (load it from .env: set -a; . ../.env; set +a)")
	}

	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(5 * time.Minute)

	const attempts = 5
	for i := 1; ; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err = db.PingContext(ctx)
		cancel()
		if err == nil {
			log.Printf("connected to mysql %s/%s", cfg.Addr, cfg.DBName)
			return db, nil
		}
		if i == attempts {
			db.Close()
			return nil, fmt.Errorf("ping mysql at %s/%s as %q: %w", cfg.Addr, cfg.DBName, cfg.User, err)
		}
		log.Printf("mysql not ready (attempt %d/%d): %v", i, attempts, err)
		time.Sleep(2 * time.Second)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
