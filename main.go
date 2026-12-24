package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
)

// Start a pgxpool
func newPool(ctx context.Context, connString string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(connString)

	if err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}

	// configure the pool
	cfg.MaxConns = 20
	cfg.MinConns = 2
	cfg.MaxConnLifetime = 30 * time.Minute
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.HealthCheckPeriod = 30 * time.Second

	pool, err := pgxpool.NewWithConfig(ctx, cfg)

	if err != nil {
		return nil, fmt.Errorf("new with config: %w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("pool ping: %w", err)
	}

	return pool, nil
}

// Notify when terminal is killed and proceed to shutdown the server
// Exit if DATABASE_URL is missing or new pool creation fails
func main() {

	// return copy of parent context when signal arrives
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// env file and database connection string checks
	err := godotenv.Load()
	if err != nil && !os.IsNotExist(err) {
		log.Printf("could not load the env file: %v", err)
	}

	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		log.Fatalf("DATABASE_URL is required")
	}

	// pool creation check
	pool, err := newPool(ctx, dbURL)
	if err != nil {
		log.Fatalf("Couldn't connect to the database: %v", err)
	}

	defer pool.Close()

	// create the http server
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	store := NewStore(pool)
	isProd := os.Getenv("ENV") == "production"
	api := &API{store: store, isProd: isProd}

	smtpHost := os.Getenv("SMTP_HOST")
	smtpPort := os.Getenv("SMTP_PORT")

	if smtpPort == "" {
		smtpPort = "1025"
	}

	var emailSender EmailSender
	if smtpHost != "" {
		emailSender = &SMTPSender{
			Host:     smtpHost,
			Port:     smtpPort,
			Username: os.Getenv("SMTP_USER"),
			Password: os.Getenv("SMTP_PASS"),
		}
	} else {
		log.Printf("SMTP_HOST not set, using log only email sender")
		emailSender = &LogEmailSender{}
	}

	worker := NewWorker(store, emailSender, 500*time.Millisecond)
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		worker.Run(ctx)
	}()

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           api.routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		log.Printf("listening on :%s", port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("listen: %v", err)
		}
	}()

	// wait fot signal
	<-ctx.Done()

	// proceed with shutdown, take 5 seconds, log if any errors
	log.Println("shutting down...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown error: %v", err)
	}

	<-workerDone
	log.Println("stopped")
}
