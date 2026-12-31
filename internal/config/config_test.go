package config

import (
	"strings"
	"testing"
	"time"
)

var names = []string{
	"PORT", "PROVIDER_TIMEOUT", "PROVIDER_ATTEMPT_TIMEOUT", "PROVIDER_MAX_ATTEMPTS", "PROVIDER_RATE_PER_SECOND",
	"PROVIDER_RATE_BURST", "CACHE_TTL", "CACHE_PARTIAL_TTL", "CACHE_MAX_ENTRIES", "AIRASIA_SUCCESS_RATE",
}

// setenv clears every setting, so the developer's own environment cannot
// affect the result, and then applies vars.
func setenv(t *testing.T, vars map[string]string) {
	t.Helper()
	for _, name := range names {
		t.Setenv(name, "")
	}
	for name, value := range vars {
		t.Setenv(name, value)
	}
}

func TestDefaults(t *testing.T) {
	setenv(t, nil)
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	// These are the defaults documented in the README.
	want := Config{
		Port: 8080, ProviderTimeout: 2 * time.Second, AttemptTimeout: 600 * time.Millisecond, MaxAttempts: 3,
		RatePerSecond: 20, RateBurst: 20, CacheTTL: time.Minute, PartialCacheTTL: 5 * time.Second,
		CacheEntries: 1000, AirAsiaSuccessRate: 0.9,
	}
	if got != want {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestEveryVariableIsRead(t *testing.T) {
	setenv(t, map[string]string{
		"PORT": "9000", "PROVIDER_TIMEOUT": "3s", "PROVIDER_ATTEMPT_TIMEOUT": "1s", "PROVIDER_MAX_ATTEMPTS": "5",
		"PROVIDER_RATE_PER_SECOND": "1.5", "PROVIDER_RATE_BURST": "2", "CACHE_TTL": "0s", "CACHE_PARTIAL_TTL": "1s",
		"CACHE_MAX_ENTRIES": "7", "AIRASIA_SUCCESS_RATE": "0",
	})
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		Port: 9000, ProviderTimeout: 3 * time.Second, AttemptTimeout: time.Second, MaxAttempts: 5,
		RatePerSecond: 1.5, RateBurst: 2, CacheTTL: 0, PartialCacheTTL: time.Second,
		CacheEntries: 7, AirAsiaSuccessRate: 0,
	}
	if got != want {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestInvalidValuesAreRejected(t *testing.T) {
	for _, tt := range []struct{ name, value, message string }{
		{"PORT", "abc", "PORT"},
		{"PROVIDER_TIMEOUT", "2", "PROVIDER_TIMEOUT"}, // a duration needs a unit
		{"PROVIDER_TIMEOUT", "0s", "must be positive"},
		{"PROVIDER_ATTEMPT_TIMEOUT", "-1s", "must be positive"},
		{"PROVIDER_MAX_ATTEMPTS", "0", "must be positive"},
		{"PROVIDER_RATE_PER_SECOND", "0", "must be positive"},
		{"PROVIDER_RATE_BURST", "0", "must be positive"},
		{"AIRASIA_SUCCESS_RATE", "1.1", "between 0 and 1"},
		{"AIRASIA_SUCCESS_RATE", "-0.1", "between 0 and 1"},
	} {
		t.Run(tt.name+"="+tt.value, func(t *testing.T) {
			setenv(t, map[string]string{tt.name: tt.value})
			if _, err := Load(); err == nil || !strings.Contains(err.Error(), tt.message) {
				t.Errorf("error = %v, want one containing %q", err, tt.message)
			}
		})
	}
}

func TestAllProblemsAreReportedTogether(t *testing.T) {
	setenv(t, map[string]string{"PORT": "abc", "CACHE_TTL": "soon"})
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "PORT") || !strings.Contains(err.Error(), "CACHE_TTL") {
		t.Errorf("error = %v, want both PORT and CACHE_TTL", err)
	}
}
