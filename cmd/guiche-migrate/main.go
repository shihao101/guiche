package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/database/migrate"
	"github.com/shihao101/guiche/migrations"
)

func main() {
	if err := run(); err != nil {
		log.Printf("database migration failed: %v", err)
		os.Exit(1)
	}
}

func run() error {
	databaseURL := os.Getenv("GQ_DATABASE_URL")
	if databaseURL == "" {
		return errors.New("GQ_DATABASE_URL is required")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	poolConfig, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return fmt.Errorf("parse database configuration: %w", err)
	}
	poolConfig.MaxConns = 2
	poolConfig.MinConns = 0
	poolConfig.MaxConnLifetime = 30 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return fmt.Errorf("create PostgreSQL connection pool: %w", err)
	}
	defer pool.Close()

	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		return fmt.Errorf("connect to PostgreSQL: %w", err)
	}

	if err := migrate.Run(ctx, pool, migrations.Files); err != nil {
		return err
	}
	current, err := migrate.IsCurrent(ctx, pool, migrations.Files)
	if err != nil {
		return err
	}
	if !current {
		return errors.New("database migration history does not match this release")
	}

	applied, err := migrate.ListApplied(ctx, pool)
	if err != nil {
		return err
	}
	fmt.Printf("鬼車 PostgreSQL schema is current: %d migrations applied.\n", len(applied))
	for _, record := range applied {
		fmt.Printf("%s  %s  %s\n", record.Version, record.Filename, record.Checksum)
	}
	return nil
}
