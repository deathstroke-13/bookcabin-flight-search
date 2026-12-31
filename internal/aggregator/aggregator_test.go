package aggregator

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"bookcabin-flight-search/internal/flight"
	"bookcabin-flight-search/internal/provider"
)

type stub struct {
	name string
	fn   func(context.Context) (provider.Result, error)
}

func (s stub) Name() string { return s.name }
func (s stub) Search(ctx context.Context, _ flight.Query) (provider.Result, error) {
	return s.fn(ctx)
}

var query = flight.Query{Origin: "CGK", Destination: "DPS", Date: "2025-12-15", Passengers: 2, Cabin: flight.Economy}

func offer(providerName, number string, price int64, edit ...func(*flight.Flight)) flight.Flight {
	at := time.Date(2025, 12, 15, 6, 0, 0, 0, time.UTC)
	f := flight.Flight{
		Provider: providerName, Number: number, Cabin: flight.Economy, AvailableSeats: 5,
		Departure: flight.Point{Airport: "CGK", Time: at},
		Arrival:   flight.Point{Airport: "DPS", Time: at.Add(time.Hour)},
		Price:     flight.Money{Amount: price, Currency: "IDR"},
	}
	for _, e := range edit {
		e(&f)
	}
	return f
}

func returns(name string, flights ...flight.Flight) stub {
	return stub{name, func(context.Context) (provider.Result, error) { return provider.Result{Flights: flights}, nil }}
}

func fetch(providers ...provider.Provider) Result {
	return New(providers, 50*time.Millisecond, slog.New(slog.NewTextHandler(io.Discard, nil))).Fetch(context.Background(), query)
}

func TestFailuresAreIsolated(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	start := time.Now()
	res := fetch(
		returns("good", offer("good", "GA1", 100)),
		stub{"down", func(context.Context) (provider.Result, error) { return provider.Result{}, errors.New("secret detail") }},
		stub{"panics", func(context.Context) (provider.Result, error) { panic("boom") }},
		stub{"ignores ctx", func(context.Context) (provider.Result, error) { <-release; return provider.Result{}, nil }},
	)
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Errorf("took %v, a stuck provider must not hold up the search", d)
	}
	if len(res.Flights) != 1 || res.Queried != 4 {
		t.Errorf("got %d flights from %d providers", len(res.Flights), res.Queried)
	}
	want := []Failure{{"down", "unavailable"}, {"panics", "unavailable"}, {"ignores ctx", "timeout"}}
	if len(res.Failures) != len(want) {
		t.Fatalf("failures = %+v", res.Failures)
	}
	for i := range want {
		if res.Failures[i] != want[i] {
			t.Errorf("failure %d = %+v, want %+v", i, res.Failures[i], want[i])
		}
	}
}

func TestProvidersRunInParallel(t *testing.T) {
	slow := stub{"slow", func(context.Context) (provider.Result, error) {
		time.Sleep(20 * time.Millisecond)
		return provider.Result{}, nil
	}}
	// One after another this would need 100ms and hit the 50ms timeout.
	if res := fetch(slow, slow, slow, slow, slow); len(res.Failures) != 0 {
		t.Errorf("failures = %+v", res.Failures)
	}
}

func TestSameFlightIsMergedAndPriceCompared(t *testing.T) {
	res := fetch(
		returns("a", offer("a", "GA1", 300), offer("a", "GA2", 50)),
		returns("b", offer("b", "GA1", 100)),
		returns("c", offer("c", "GA1", 200)),
		// Cheapest, but cannot seat both passengers, so it must not win.
		returns("d", offer("d", "GA1", 10, func(f *flight.Flight) { f.AvailableSeats = 1 })),
	)
	if len(res.Flights) != 2 {
		t.Fatalf("got %d flights, want 2", len(res.Flights))
	}
	best := res.Flights[1]
	if best.Provider != "b" || len(best.OtherOffers) != 2 || best.OtherOffers[0].Provider != "c" || best.OtherOffers[1].Provider != "a" {
		t.Errorf("merged flight = %+v", best)
	}
}

func TestNonMatchingFlightsAreDropped(t *testing.T) {
	res := fetch(returns("a",
		offer("a", "GA1", 1, func(f *flight.Flight) { f.Arrival.Airport = "SUB" }),
		offer("a", "GA2", 1, func(f *flight.Flight) { f.Departure.Time = f.Departure.Time.AddDate(0, 0, 1) }),
		offer("a", "GA3", 1, func(f *flight.Flight) { f.Cabin = flight.Business }),
	))
	if len(res.Flights) != 0 {
		t.Errorf("got %+v", res.Flights)
	}
}
