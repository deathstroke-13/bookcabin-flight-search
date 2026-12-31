package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"bookcabin-flight-search/internal/aggregator"
	"bookcabin-flight-search/internal/config"
	"bookcabin-flight-search/internal/httpapi"
	"bookcabin-flight-search/internal/provider"
	"bookcabin-flight-search/internal/search"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}

	policy := provider.Policy{
		AttemptTimeout: cfg.AttemptTimeout,
		MaxAttempts:    cfg.MaxAttempts,
		BaseBackoff:    50 * time.Millisecond,
		MaxBackoff:     500 * time.Millisecond,
		RatePerSecond:  cfg.RatePerSecond,
		Burst:          cfg.RateBurst,
	}
	providers := provider.NewMocks(cfg.AirAsiaSuccessRate)
	for i, p := range providers {
		providers[i] = provider.Protect(p, policy)
	}
	service := search.NewService(
		aggregator.New(providers, cfg.ProviderTimeout, log),
		search.Config{CacheTTL: cfg.CacheTTL, PartialCacheTTL: cfg.PartialCacheTTL, CacheEntries: cfg.CacheEntries},
	)

	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Port),
		Handler:           httpapi.NewHandler(service, log),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      cfg.ProviderTimeout + 10*time.Second,
		IdleTimeout:       time.Minute,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.ListenAndServe() }()
	log.Info("listening", "url", fmt.Sprintf("http://localhost:%d", cfg.Port), "docs", fmt.Sprintf("http://localhost:%d/docs/", cfg.Port))

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
