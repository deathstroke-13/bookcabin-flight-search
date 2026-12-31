// Package aggregator queries every provider in parallel and merges the results.
package aggregator

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"bookcabin-flight-search/internal/flight"
	"bookcabin-flight-search/internal/provider"
)

type Aggregator struct {
	providers []provider.Provider
	timeout   time.Duration
	log       *slog.Logger
}

// New builds an Aggregator. timeout is the total budget for each provider,
// including retries, and therefore also bounds the whole fetch.
func New(providers []provider.Provider, timeout time.Duration, log *slog.Logger) *Aggregator {
	return &Aggregator{providers, timeout, log}
}

type Result struct {
	Flights  []flight.Flight
	Queried  int
	Failures []Failure
	Rejected int // records dropped because they failed validation
}

type Failure struct {
	Provider string
	Reason   string // safe to show to API clients
}

// Fetch never fails as a whole: a provider that errors, times out or panics
// is reported in Failures and the others are still returned.
func (a *Aggregator) Fetch(ctx context.Context, q flight.Query) Result {
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()

	type outcome struct {
		index int
		res   provider.Result
		err   error
	}
	// Buffered so that a provider finishing after the deadline can still send
	// and exit instead of leaking its goroutine.
	ch := make(chan outcome, len(a.providers))
	for i, p := range a.providers {
		go func() {
			res, err := searchSafely(ctx, p, q)
			ch <- outcome{i, res, err}
		}()
	}

	outcomes := make([]outcome, len(a.providers))
	for i := range outcomes {
		outcomes[i].err = context.DeadlineExceeded // until it reports back
	}
collect:
	for range a.providers {
		select {
		case o := <-ch:
			outcomes[o.index] = o
		case <-ctx.Done():
			break collect // do not wait for a provider that ignores ctx
		}
	}

	out := Result{Queried: len(a.providers)}
	var flights []flight.Flight
	for i, o := range outcomes { // provider order, so results are deterministic
		name := a.providers[i].Name()
		if o.err != nil {
			a.log.WarnContext(ctx, "provider failed", "provider", name, "error", o.err)
			out.Failures = append(out.Failures, Failure{name, reason(o.err)})
			continue
		}
		for _, err := range o.res.Rejected {
			a.log.WarnContext(ctx, "flight rejected", "provider", name, "error", err)
		}
		out.Rejected += len(o.res.Rejected)
		for _, f := range o.res.Flights {
			if q.Matches(f) {
				flights = append(flights, f)
			}
		}
	}
	out.Flights = mergeOffers(flights)
	return out
}

func searchSafely(ctx context.Context, p provider.Provider, q flight.Query) (res provider.Result, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return p.Search(ctx, q)
}

func reason(err error) string {
	switch {
	case errors.Is(err, provider.ErrRateLimited):
		return "rate_limited"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, provider.ErrInvalidResponse):
		return "invalid_response"
	default:
		return "unavailable"
	}
}

// mergeOffers compares prices for the same physical flight, identified by
// flight number and departure instant. The cheapest offer represents the
// flight and the rest are attached to it, cheapest first.
func mergeOffers(flights []flight.Flight) []flight.Flight {
	type key struct {
		number  string
		departs int64
	}
	byPrice := slices.Clone(flights)
	slices.SortStableFunc(byPrice, func(a, b flight.Flight) int {
		return cmp.Compare(a.Price.Amount, b.Price.Amount)
	})

	merged := make([]flight.Flight, 0, len(byPrice))
	seen := make(map[key]int, len(byPrice))
	for _, f := range byPrice {
		k := key{f.Number, f.Departure.Time.Unix()}
		i, dup := seen[k]
		if !dup {
			seen[k] = len(merged)
			merged = append(merged, f)
			continue
		}
		merged[i].OtherOffers = append(merged[i].OtherOffers, flight.Offer{
			Provider: f.Provider, Price: f.Price, AvailableSeats: f.AvailableSeats,
		})
	}
	return merged
}
