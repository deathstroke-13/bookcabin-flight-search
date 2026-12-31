package search

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"bookcabin-flight-search/internal/aggregator"
	"bookcabin-flight-search/internal/flight"
)

func mk(id string, price int64, departHour, minutes, stops int) flight.Flight {
	at := time.Date(2025, 12, 15, departHour, 0, 0, 0, time.UTC)
	d := time.Duration(minutes) * time.Minute
	return flight.Flight{
		ID: id, AirlineCode: id[:2], AirlineName: "Airline " + id[:2], Stops: stops, Duration: d,
		Price:     flight.Money{Amount: price, Currency: "IDR"},
		Departure: flight.Point{Time: at}, Arrival: flight.Point{Time: at.Add(d)},
	}
}

var sample = []flight.Flight{
	mk("GA1", 1000, 6, 100, 0),
	mk("JT1", 800, 23, 110, 0),
	mk("QZ1", 500, 15, 400, 2),
	mk("QZ2", 800, 2, 200, 1),
}

type fakeFetcher struct {
	calls  atomic.Int32
	delay  time.Duration
	result aggregator.Result
}

func (f *fakeFetcher) Fetch(context.Context, flight.Query) aggregator.Result {
	f.calls.Add(1)
	time.Sleep(f.delay)
	return f.result
}

func newTestService(f *fakeFetcher) *Service {
	return NewService(f, Config{CacheTTL: time.Minute, PartialCacheTTL: 20 * time.Millisecond, CacheEntries: 10})
}

func ids(flights []flight.Flight) []string {
	out := []string{}
	for _, f := range flights {
		out = append(out, f.ID)
	}
	return out
}

func ptr[T any](v T) *T { return &v }

func TestFilters(t *testing.T) {
	tests := []struct {
		name   string
		filter Filter
		want   []string
	}{
		{"none", Filter{}, []string{"GA1", "JT1", "QZ1", "QZ2"}},
		{"price bounds are inclusive", Filter{MinPrice: ptr(int64(500)), MaxPrice: ptr(int64(800))}, []string{"JT1", "QZ1", "QZ2"}},
		{"direct only", Filter{MaxStops: ptr(0)}, []string{"GA1", "JT1"}},
		{"airline code or name", Filter{Airlines: []string{"ga", "airline jt"}}, []string{"GA1", "JT1"}},
		{"duration", Filter{MinDuration: ptr(110 * time.Minute), MaxDuration: ptr(200 * time.Minute)}, []string{"JT1", "QZ2"}},
		{"departure", Filter{Departure: &Window{6 * 60, 15 * 60}}, []string{"GA1", "QZ1"}},
		{"departure across midnight", Filter{Departure: &Window{22 * 60, 5 * 60}}, []string{"JT1", "QZ2"}},
		{"arrival", Filter{Arrival: &Window{7 * 60, 8 * 60}}, []string{"GA1"}},
		{"combined", Filter{MaxStops: ptr(1), MaxPrice: ptr(int64(800)), Airlines: []string{"QZ"}}, []string{"QZ2"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ids(tt.filter.apply(sample)); !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSort(t *testing.T) {
	tests := map[Sort][]string{
		PriceAsc:      {"QZ1", "JT1", "QZ2", "GA1"}, // JT1 and QZ2 tie, ID decides
		PriceDesc:     {"GA1", "JT1", "QZ2", "QZ1"},
		DurationAsc:   {"GA1", "JT1", "QZ2", "QZ1"},
		DurationDesc:  {"QZ1", "QZ2", "JT1", "GA1"},
		DepartureAsc:  {"QZ2", "GA1", "QZ1", "JT1"},
		DepartureDesc: {"JT1", "QZ1", "GA1", "QZ2"},
		ArrivalAsc:    {"QZ2", "GA1", "QZ1", "JT1"},
		ArrivalDesc:   {"JT1", "QZ1", "GA1", "QZ2"},
		BestValue:     {"JT1", "GA1", "QZ1", "QZ2"},
	}
	for s, want := range tests {
		flights := score(sample)
		sortFlights(flights, s)
		if got := ids(flights); !slices.Equal(got, want) {
			t.Errorf("%s: got %v, want %v", s, got, want)
		}
	}
}

func TestScore(t *testing.T) {
	got := score(sample)
	// GA1: 0.5*500/1000 + 0.3*100/100 + 0.2 = 0.75
	if got[0].Score != 75 {
		t.Errorf("GA1 score = %v, want 75", got[0].Score)
	}
	if sample[0].Score != 0 {
		t.Error("score changed its input, which may be shared through the cache")
	}
	if only := score(sample[:1]); only[0].Score != 100 {
		t.Errorf("a single direct flight should score 100, got %v", only[0].Score)
	}
}

func TestCacheIgnoresFiltersAndKeepsScores(t *testing.T) {
	f := &fakeFetcher{result: aggregator.Result{Queried: 1, Flights: sample}}
	s := newTestService(f)
	first, err := s.Search(context.Background(), Criteria{Sort: BestValue})
	if err != nil || first.CacheHit {
		t.Fatalf("first search: hit=%v err=%v", first.CacheHit, err)
	}
	second, err := s.Search(context.Background(), Criteria{Sort: PriceDesc, Filter: Filter{Airlines: []string{"GA"}}})
	if err != nil || !second.CacheHit || f.calls.Load() != 1 {
		t.Fatalf("second search: hit=%v calls=%d err=%v", second.CacheHit, f.calls.Load(), err)
	}
	if second.Flights[0].Score != 75 {
		t.Errorf("score changed with the filter: %v", second.Flights[0].Score)
	}
}

func TestPartialResultsExpireSooner(t *testing.T) {
	f := &fakeFetcher{result: aggregator.Result{Queried: 2, Flights: sample, Failures: []aggregator.Failure{{Provider: "x"}}}}
	s := newTestService(f)
	s.Search(context.Background(), Criteria{Sort: BestValue})
	time.Sleep(30 * time.Millisecond)
	if res, _ := s.Search(context.Background(), Criteria{Sort: BestValue}); res.CacheHit {
		t.Error("a partial result outlived its short TTL")
	}
}

func TestTotalFailureIsAnErrorAndNotCached(t *testing.T) {
	f := &fakeFetcher{result: aggregator.Result{Queried: 1, Failures: []aggregator.Failure{{Provider: "x"}}}}
	s := newTestService(f)
	for range 2 {
		if _, err := s.Search(context.Background(), Criteria{Sort: BestValue}); !errors.Is(err, ErrAllProvidersFailed) {
			t.Fatalf("err = %v", err)
		}
	}
	if f.calls.Load() != 2 {
		t.Errorf("calls = %d, want 2", f.calls.Load())
	}
}

func TestConcurrentMissesShareOneFetch(t *testing.T) {
	f := &fakeFetcher{delay: 50 * time.Millisecond, result: aggregator.Result{Queried: 1, Flights: sample}}
	s := newTestService(f)

	// The caller that starts the fetch gives up; the others must not notice.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		if _, err := s.Search(ctx, Criteria{Sort: BestValue}); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("err = %v, want deadline exceeded", err)
		}
	}()
	time.Sleep(5 * time.Millisecond)
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.Search(context.Background(), Criteria{Sort: BestValue}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := f.calls.Load(); n != 1 {
		t.Errorf("fetched %d times, want 1", n)
	}
}
