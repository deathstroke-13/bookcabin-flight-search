package provider

import (
	"context"
	"embed"
	"fmt"
	"math/rand/v2"
	"time"

	"bookcabin-flight-search/internal/flight"
)

//go:embed mockdata/*.json
var mockData embed.FS

// MockTransport simulates an airline API: it waits, sometimes fails, then
// returns a canned payload. Like the supplied fixtures, it ignores the query.
type MockTransport struct {
	Body        []byte
	MinDelay    time.Duration
	MaxDelay    time.Duration
	SuccessRate float64 // 1 means it never fails
}

func (m MockTransport) Fetch(ctx context.Context, _ flight.Query) ([]byte, error) {
	delay := m.MinDelay
	if m.MaxDelay > m.MinDelay {
		delay += rand.N(m.MaxDelay - m.MinDelay)
	}
	if err := sleep(ctx, delay); err != nil {
		return nil, err
	}
	if rand.Float64() >= m.SuccessRate {
		return nil, fmt.Errorf("%w: simulated upstream error", ErrUnavailable)
	}
	return m.Body, nil
}

// NewMocks returns the four assignment providers with their specified latency.
func NewMocks(airAsiaSuccessRate float64) []Provider {
	mock := func(file string, minMS, maxMS int, successRate float64) Transport {
		body, err := mockData.ReadFile("mockdata/" + file)
		if err != nil {
			panic(err) // embedded at build time, so this is a programming error
		}
		ms := time.Millisecond
		return MockTransport{body, time.Duration(minMS) * ms, time.Duration(maxMS) * ms, successRate}
	}
	return []Provider{
		NewGaruda(mock("garuda_indonesia_search_response.json", 50, 100, 1)),
		NewLion(mock("lion_air_search_response.json", 100, 200, 1)),
		NewBatik(mock("batik_air_search_response.json", 200, 400, 1)),
		NewAirAsia(mock("airasia_search_response.json", 50, 150, airAsiaSuccessRate)),
	}
}

// sleep waits for d or until ctx ends, whichever is first.
func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
