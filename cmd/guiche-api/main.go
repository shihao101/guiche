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
	"time"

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

	api := httpapi.New(cfg, httpapi.BuildInfo{Version: version, BuildID: buildID}, logger)
	listener, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return err
	}

	serverErr := make(chan error, 1)
	go func() {
		logger.Info("Guiche API listening",
			slog.String("address", cfg.HTTPAddr),
			slog.String("environment", cfg.Environment),
			slog.String("version", version),
			slog.String("build_id", buildID),
		)
		serverErr <- serveOnListener(api, listener)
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

func serveOnListener(api *httpapi.Server, listener net.Listener) error {
	return api.Serve(listener)
}

// Keep the timeout parser referenced here so build metadata and runtime configuration
// remain in one place when service startup is expanded.
var _ = time.Second
