// Package provider adapts each airline API to the common flight model.
//
// A provider is a Transport (how bytes are obtained) plus a parser (how that
// airline's payload maps to flight.Flight). Only the transport is mocked, so
// moving to a real API means replacing the transport and nothing else.
package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"bookcabin-flight-search/internal/flight"
)

var (
	// ErrUnavailable marks transient failures that are worth retrying.
	ErrUnavailable = errors.New("provider unavailable")
	// ErrInvalidResponse marks payloads that could not be understood.
	ErrInvalidResponse = errors.New("invalid provider response")
	// ErrRateLimited means our own limiter could not admit the call in time.
	ErrRateLimited = errors.New("provider rate limit exceeded")
)

type Provider interface {
	Name() string
	Search(ctx context.Context, q flight.Query) (Result, error)
}

type Result struct {
	Flights []flight.Flight
	// Rejected holds one error per record that failed validation.
	Rejected []error
}

// Transport performs the call to the airline and returns the raw body.
type Transport interface {
	Fetch(ctx context.Context, q flight.Query) ([]byte, error)
}

type client struct {
	name      string
	transport Transport
	parse     func([]byte) (Result, error)
}

func (c client) Name() string { return c.name }

func (c client) Search(ctx context.Context, q flight.Query) (Result, error) {
	body, err := c.transport.Fetch(ctx, q)
	if err != nil {
		return Result{}, err
	}
	res, err := c.parse(body)
	if err != nil {
		return Result{}, fmt.Errorf("%w: %w", ErrInvalidResponse, err)
	}
	return res, nil
}

// convertAll decodes records one at a time so that a single malformed record
// is rejected on its own instead of discarding the provider's whole response.
func convertAll[T any](raw []json.RawMessage, convert func(T) (flight.Flight, error)) Result {
	res := Result{Flights: make([]flight.Flight, 0, len(raw))}
	for i, r := range raw {
		var rec T
		if err := json.Unmarshal(r, &rec); err != nil {
			res.Rejected = append(res.Rejected, fmt.Errorf("record %d: %w", i, err))
			continue
		}
		f, err := convert(rec)
		if err != nil {
			res.Rejected = append(res.Rejected, fmt.Errorf("record %d: %w", i, err))
			continue
		}
		res.Flights = append(res.Flights, f)
	}
	return res
}
