// Package config reads the server settings from environment variables.
// The names match docker-compose.yml and .env.example.
package config

import (
	"errors"
	"net"
	"os"
	"time"

	"github.com/go-sql-driver/mysql"
)

type Config struct {
	Port string
	DB   DB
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
		Port: envOr("PORT", "8080"),
		DB: DB{
			Host:     envOr("DB_HOST", "127.0.0.1"),
			Port:     envOr("DB_PORT", "3306"),
			Name:     envOr("DB_NAME", "webshop_db"),
			User:     os.Getenv("DB_USER"),
			Password: os.Getenv("DB_PASSWORD"),
		},
	}
	if c.DB.User == "" {
		return c, errors.New("DB_USER is not set (load .env first: set -a; . ../.env; set +a)")
	}
	return c, nil
}

// DSN returns the go-sql-driver/mysql connection string. Times are read as UTC time.Time.
func (d DB) DSN() string {
	cfg := mysql.NewConfig()
	cfg.User = d.User
	cfg.Passwd = d.Password
	cfg.Net = "tcp"
	cfg.Addr = net.JoinHostPort(d.Host, d.Port)
	cfg.DBName = d.Name
	cfg.ParseTime = true
	cfg.Loc = time.UTC
	return cfg.FormatDSN()
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
