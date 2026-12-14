package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/shihao101/guiche/internal/platform/config"
	"github.com/shihao101/guiche/internal/platform/httpapi"
)

var (
	version = "dev"
	buildID = "local"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("service stopped with error", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	buildVersion := version
	if buildVersion == "" || buildVersion == "dev" {
		buildVersion = cfg.Version
	}
	buildIdentifier := buildID
	if buildIdentifier == "" || buildIdentifier == "local" {
		buildIdentifier = cfg.BuildID
	}

	api := httpapi.New(cfg, httpapi.BuildInfo{
		Version: buildVersion,
		BuildID: buildIdentifier,
	}, logger)

	listener, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return err
	}

	serverErr := make(chan error, 1)
	go func() {
		logger.Info("Guiche API listening",
			slog.String("address", cfg.HTTPAddr),
			slog.String("environment", cfg.Environment),
			slog.String("version", buildVersion),
			slog.String("build_id", buildIdentifier),
		)
		serverErr <- api.Serve(listener)
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	select {
	case err := <-serverErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		return api.Shutdown(shutdownCtx)
	}
}
