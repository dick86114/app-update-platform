// Command dist-publisher is the app-update distribution publish API server.
// It listens on a loopback address behind OpenResty and only handles
// authenticated writes (publish/rollback) plus health checks; static reads
// are served by OpenResty from the same data directory.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"syscall"
	"time"

	"github.com/dick86114/app-update-platform/server/internal/config"
	"github.com/dick86114/app-update-platform/server/internal/publish"
)

// version may be overridden at build time with
// -ldflags "-X main.version=<version>".
var version = "dev"

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)
	if err := run(logger); err != nil {
		logger.Error("fatal", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	svc, err := publish.NewService(cfg, logger)
	if err != nil {
		return err
	}

	ln, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return err
	}

	srv := &http.Server{
		Handler:           publish.NewHandler(svc, logger),
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		MaxHeaderBytes:    1 << 20,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		logger.Info("dist-publisher listening",
			"addr", ln.Addr().String(),
			"data_dir", cfg.DataDir,
			"base_url", cfg.BaseURL,
			"products", productIDs(cfg),
			"serve_static", cfg.ServeStatic,
			"version", version,
		)
		errCh <- srv.Serve(ln)
	}()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		logger.Info("shutdown signal received")
		shutCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutCtx); err != nil {
			_ = srv.Close()
			return err
		}
		if err := <-errCh; err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}

func productIDs(cfg config.Config) []string {
	ids := make([]string, 0, len(cfg.Tokens))
	for p := range cfg.Tokens {
		ids = append(ids, p)
	}
	sort.Strings(ids)
	return ids
}
