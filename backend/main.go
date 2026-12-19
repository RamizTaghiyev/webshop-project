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

	_ "github.com/go-sql-driver/mysql"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/api"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/config"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/mail"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/payments"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/storage"
)

func main() {
	if handled, err := runCommand(os.Args[1:]); handled {
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		return
	}

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	conn, err := openDB(cfg.DB)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer conn.Close()

	store, err := storage.NewLocal(cfg.Storage.Dir)
	if err != nil {
		log.Fatalf("storage: %v", err)
	}

	// Payments: Xsolla Pay Station, by default on Xsolla's public demo project
	// (no credentials). XSOLLA_PROJECT_ID= (empty) turns checkout off.
	var pay payments.Provider
	if x := cfg.Xsolla; x.ProjectID != "" {
		pay = payments.NewXsolla(payments.XsollaConfig{
			ProjectID: x.ProjectID, Sandbox: x.Sandbox, APIURL: x.APIURL,
			ReturnURL: strings.TrimRight(cfg.PublicBaseURL, "/") + "/checkout/success?order_id={order_id}",
		})
		log.Printf("payments: xsolla project %s (sandbox %v)", x.ProjectID, x.Sandbox)
	} else {
		log.Println("payments: XSOLLA_PROJECT_ID is empty; checkout is disabled")
	}
	// Delivery email: SMTP (Mailpit in development), or only logged without SMTP_HOST.
	var mailer mail.Mailer = mail.Log{}
	if m := cfg.Delivery.SMTP; m.Host != "" {
		mailer = mail.SMTP{Host: m.Host, Port: m.Port, User: m.User, Password: m.Password, From: m.From}
		log.Printf("mail: smtp %s:%s", m.Host, m.Port)
	} else {
		log.Println("mail: SMTP_HOST is empty; delivery emails are only logged")
	}
	apiServer := api.NewServer(conn, cfg, store, pay, mailer)

	// The sweeper polls Xsolla for payments, releases stock held by checkouts that were never paid,
	// sends delivery emails and deletes expired admin sessions.
	sweepCtx, stopSweeper := context.WithCancel(context.Background())
	defer stopSweeper()
	go apiServer.RunSweeper(sweepCtx, time.Minute)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           apiServer.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	// Start the server in the background so main can wait for a shutdown signal.
	go func() {
		log.Printf("listening on http://localhost:%s", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server error: %v", err)
		}
	}()

	// Wait for Ctrl+C (SIGINT) or SIGTERM (e.g. from Docker), then shut down cleanly.
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	log.Println("shutting down...")
	stopSweeper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("shutdown error: %v", err)
	}
}

// openDB opens the connection pool and waits (a few retries) until MySQL answers,
// so a container start-up race doesn't kill the API.
func openDB(c config.DB) (*sql.DB, error) {
	conn, err := sql.Open("mysql", c.DSN())
	if err != nil {
		return nil, fmt.Errorf("open: %w", err)
	}
	conn.SetMaxOpenConns(10)
	conn.SetMaxIdleConns(5)
	conn.SetConnMaxLifetime(5 * time.Minute)

	const attempts = 5
	for i := 1; ; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err = conn.PingContext(ctx)
		cancel()
		if err == nil {
			log.Printf("connected to mysql %s:%s/%s", c.Host, c.Port, c.Name)
			return conn, nil
		}
		if i == attempts {
			conn.Close()
			return nil, fmt.Errorf("ping mysql at %s:%s/%s as %q: %w", c.Host, c.Port, c.Name, c.User, err)
		}
		log.Printf("mysql not ready (attempt %d/%d): %v", i, attempts, err)
		time.Sleep(2 * time.Second)
	}
}
