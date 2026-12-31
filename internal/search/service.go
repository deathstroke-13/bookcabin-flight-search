// Package search is the application layer: cache, then aggregate, score,
// filter and sort.
package search

import (
	"context"
	"errors"
	"sync"
	"time"

	"bookcabin-flight-search/internal/aggregator"
	"bookcabin-flight-search/internal/cache"
	"bookcabin-flight-search/internal/flight"
)

// ErrAllProvidersFailed is returned when there is nothing to show because
// every provider failed, as opposed to a search that matched no flights.
var ErrAllProvidersFailed = errors.New("all flight providers failed")

type Fetcher interface {
	Fetch(ctx context.Context, q flight.Query) aggregator.Result
}

type Config struct {
	CacheTTL time.Duration
	// PartialCacheTTL applies when some providers failed. It is short so that
	// a recovered provider reappears quickly, but not zero, so that an outage
	// does not send every request to the providers that still work.
	PartialCacheTTL time.Duration
	CacheEntries    int
}

type Service struct {
	fetcher Fetcher
	cfg     Config
	cache   *cache.Cache[flight.Query, aggregator.Result]

	mu       sync.Mutex
	inflight map[flight.Query]*call
}

type call struct {
	done   chan struct{}
	result aggregator.Result
}

func NewService(f Fetcher, cfg Config) *Service {
	return &Service{
		fetcher:  f,
		cfg:      cfg,
		cache:    cache.New[flight.Query, aggregator.Result](cfg.CacheEntries),
		inflight: make(map[flight.Query]*call),
	}
}

type Criteria struct {
	Query  flight.Query
	Filter Filter
	Sort   Sort
}

type Result struct {
	Query    flight.Query
	Flights  []flight.Flight
	Queried  int
	Failures []aggregator.Failure
	Rejected int
	Elapsed  time.Duration
	CacheHit bool
}

func (s *Service) Search(ctx context.Context, c Criteria) (Result, error) {
	start := time.Now()
	data, hit, err := s.load(ctx, c.Query)
	if err != nil {
		return Result{}, err
	}
	// Scored before filtering, so a flight keeps its score when the user
	// changes filters.
	flights := c.Filter.apply(score(data.Flights))
	sortFlights(flights, c.Sort)

	return Result{
		Query:    c.Query,
		Flights:  flights,
		Queried:  data.Queried,
		Failures: data.Failures,
		Rejected: data.Rejected,
		Elapsed:  time.Since(start),
		CacheHit: hit,
	}, nil
}

// SearchLegs runs one search per leg in parallel, for round trips and
// multi-city journeys. It fails if any leg fails.
func (s *Service) SearchLegs(ctx context.Context, legs []Criteria) ([]Result, error) {
	results := make([]Result, len(legs))
	errs := make([]error, len(legs))
	var wg sync.WaitGroup
	for i, leg := range legs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = s.Search(ctx, leg)
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return results, nil
}

// load returns provider data from the cache or fetches it. The key is the
// query alone, so changing filters or sorting never causes a refetch.
// Concurrent misses for one query share a single fetch.
func (s *Service) load(ctx context.Context, q flight.Query) (aggregator.Result, bool, error) {
	s.mu.Lock()
	if res, ok := s.cache.Get(q); ok {
		s.mu.Unlock()
		return res, true, nil
	}
	c, running := s.inflight[q]
	if !running {
		c = &call{done: make(chan struct{})}
		s.inflight[q] = c
		// Detached from ctx: if this caller hangs up, others may be waiting.
		// The aggregator applies its own timeout.
		go s.fetch(context.WithoutCancel(ctx), q, c)
	}
	s.mu.Unlock()

	select {
	case <-ctx.Done():
		return aggregator.Result{}, false, ctx.Err()
	case <-c.done:
	}
	if failedCompletely(c.result) {
		return aggregator.Result{}, false, ErrAllProvidersFailed
	}
	return c.result, false, nil
}

func (s *Service) fetch(ctx context.Context, q flight.Query, c *call) {
	c.result = s.fetcher.Fetch(ctx, q)

	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case failedCompletely(c.result): // not cached, the next request tries again
	case len(c.result.Failures) > 0:
		s.cache.Set(q, c.result, s.cfg.PartialCacheTTL)
	default:
		s.cache.Set(q, c.result, s.cfg.CacheTTL)
	}
	delete(s.inflight, q)
	close(c.done)
}

func failedCompletely(r aggregator.Result) bool {
	return r.Queried > 0 && len(r.Failures) == r.Queried
}
