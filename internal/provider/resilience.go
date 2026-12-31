package provider

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"sync"
	"time"

	"bookcabin-flight-search/internal/flight"
)

// Policy configures the protection placed around every provider.
type Policy struct {
	AttemptTimeout time.Duration // limit for one call
	MaxAttempts    int
	BaseBackoff    time.Duration // doubles on every retry
	MaxBackoff     time.Duration
	RatePerSecond  float64
	Burst          int
}

// Protect wraps p as retry(rate limit(attempt timeout(p))). The order matters:
// each retry pays for its own rate-limit token, and time spent queueing for a
// token does not eat into the attempt's timeout.
func Protect(p Provider, pol Policy) Provider {
	return &protected{Provider: p, policy: pol, limiter: newTokenBucket(pol.RatePerSecond, pol.Burst)}
}

type protected struct {
	Provider
	policy  Policy
	limiter *tokenBucket
}

func (p *protected) Search(ctx context.Context, q flight.Query) (Result, error) {
	for attempt := 1; ; attempt++ {
		if err := p.limiter.wait(ctx); err != nil {
			return Result{}, err
		}
		res, err := p.attempt(ctx, q)
		if err == nil {
			return res, nil
		}
		if !errors.Is(err, ErrUnavailable) || attempt >= p.policy.MaxAttempts {
			return Result{}, fmt.Errorf("attempt %d: %w", attempt, err)
		}
		if sleep(ctx, p.backoff(attempt)) != nil {
			return Result{}, fmt.Errorf("gave up after attempt %d: %w", attempt, err)
		}
	}
}

func (p *protected) attempt(ctx context.Context, q flight.Query) (Result, error) {
	attemptCtx, cancel := context.WithTimeout(ctx, p.policy.AttemptTimeout)
	defer cancel()
	res, err := p.Provider.Search(attemptCtx, q)
	// Only this attempt ran out of time; the caller still has some, so retry.
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		err = fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return res, err
}

// backoff is exponential with jitter over the upper half of the interval, so
// that clients which failed together do not retry together.
func (p *protected) backoff(attempt int) time.Duration {
	d := p.policy.BaseBackoff << (attempt - 1)
	if d <= 0 || d > p.policy.MaxBackoff {
		d = p.policy.MaxBackoff
	}
	if d < 2 {
		return d
	}
	return d/2 + rand.N(d/2)
}

// tokenBucket is a rate limiter. Tokens may go negative: each waiter reserves
// its slot up front, which keeps waiting callers in arrival order.
type tokenBucket struct {
	mu     sync.Mutex
	rate   float64 // tokens per second
	burst  float64
	tokens float64
	last   time.Time
}

func newTokenBucket(rate float64, burst int) *tokenBucket {
	return &tokenBucket{rate: rate, burst: float64(burst), tokens: float64(burst), last: time.Now()}
}

// wait blocks until a token is available. It fails at once when the token
// would arrive after ctx's deadline.
func (b *tokenBucket) wait(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	b.mu.Lock()
	now := time.Now()
	b.tokens = min(b.burst, b.tokens+now.Sub(b.last).Seconds()*b.rate)
	b.last = now
	var delay time.Duration
	if b.tokens < 1 {
		delay = time.Duration((1 - b.tokens) / b.rate * float64(time.Second))
	}
	if deadline, ok := ctx.Deadline(); ok && now.Add(delay).After(deadline) {
		b.mu.Unlock()
		return ErrRateLimited
	}
	b.tokens--
	b.mu.Unlock()

	if delay == 0 {
		return nil
	}
	if err := sleep(ctx, delay); err != nil {
		b.mu.Lock()
		b.tokens++ // hand the reservation back
		b.mu.Unlock()
		return err
	}
	return nil
}
