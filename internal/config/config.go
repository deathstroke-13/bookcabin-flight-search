// Package config reads settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"
)

type Config struct {
	Port               int
	ProviderTimeout    time.Duration
	AttemptTimeout     time.Duration
	MaxAttempts        int
	RatePerSecond      float64
	RateBurst          int
	CacheTTL           time.Duration
	PartialCacheTTL    time.Duration
	CacheEntries       int
	AirAsiaSuccessRate float64
}

func Load() (Config, error) {
	var errs []error
	c := Config{
		Port:               env(&errs, "PORT", 8080, strconv.Atoi),
		ProviderTimeout:    env(&errs, "PROVIDER_TIMEOUT", 2*time.Second, time.ParseDuration),
		AttemptTimeout:     env(&errs, "PROVIDER_ATTEMPT_TIMEOUT", 600*time.Millisecond, time.ParseDuration),
		MaxAttempts:        env(&errs, "PROVIDER_MAX_ATTEMPTS", 3, strconv.Atoi),
		RatePerSecond:      env(&errs, "PROVIDER_RATE_PER_SECOND", 20, parseFloat),
		RateBurst:          env(&errs, "PROVIDER_RATE_BURST", 20, strconv.Atoi),
		CacheTTL:           env(&errs, "CACHE_TTL", time.Minute, time.ParseDuration),
		PartialCacheTTL:    env(&errs, "CACHE_PARTIAL_TTL", 5*time.Second, time.ParseDuration),
		CacheEntries:       env(&errs, "CACHE_MAX_ENTRIES", 1000, strconv.Atoi),
		AirAsiaSuccessRate: env(&errs, "AIRASIA_SUCCESS_RATE", 0.9, parseFloat),
	}
	if c.ProviderTimeout <= 0 || c.AttemptTimeout <= 0 || c.MaxAttempts < 1 || c.RatePerSecond <= 0 || c.RateBurst < 1 {
		errs = append(errs, errors.New("provider timeouts, attempts and rate limits must be positive"))
	}
	if c.AirAsiaSuccessRate < 0 || c.AirAsiaSuccessRate > 1 {
		errs = append(errs, errors.New("AIRASIA_SUCCESS_RATE must be between 0 and 1"))
	}
	return c, errors.Join(errs...)
}

func env[T any](errs *[]error, name string, fallback T, parse func(string) (T, error)) T {
	raw := os.Getenv(name)
	if raw == "" {
		return fallback
	}
	v, err := parse(raw)
	if err != nil {
		*errs = append(*errs, fmt.Errorf("%s: %w", name, err))
	}
	return v
}

func parseFloat(s string) (float64, error) { return strconv.ParseFloat(s, 64) }
