package search

import (
	"slices"
	"strings"
	"time"

	"bookcabin-flight-search/internal/flight"
)

// Filter narrows a result set. Nil or empty fields do not filter, and all
// bounds are inclusive.
type Filter struct {
	MinPrice, MaxPrice       *int64
	MaxStops                 *int
	Airlines                 []string // airline codes or names, any case
	Departure, Arrival       *Window
	MinDuration, MaxDuration *time.Duration
}

// Window is a time-of-day range in minutes after midnight, local to the
// airport. From > To means the window crosses midnight (22:00 to 05:00).
type Window struct{ From, To int }

func (w Window) contains(t time.Time) bool {
	m := t.Hour()*60 + t.Minute()
	if w.From <= w.To {
		return w.From <= m && m <= w.To
	}
	return m >= w.From || m <= w.To
}

func (c Filter) matches(f flight.Flight) bool {
	switch {
	case c.MinPrice != nil && f.Price.Amount < *c.MinPrice,
		c.MaxPrice != nil && f.Price.Amount > *c.MaxPrice,
		c.MaxStops != nil && f.Stops > *c.MaxStops,
		c.MinDuration != nil && f.Duration < *c.MinDuration,
		c.MaxDuration != nil && f.Duration > *c.MaxDuration,
		c.Departure != nil && !c.Departure.contains(f.Departure.Time),
		c.Arrival != nil && !c.Arrival.contains(f.Arrival.Time):
		return false
	}
	return len(c.Airlines) == 0 || slices.ContainsFunc(c.Airlines, func(a string) bool {
		return strings.EqualFold(a, f.AirlineCode) || strings.EqualFold(a, f.AirlineName)
	})
}

// apply returns a new slice; the input may be shared through the cache.
func (c Filter) apply(flights []flight.Flight) []flight.Flight {
	out := make([]flight.Flight, 0, len(flights))
	for _, f := range flights {
		if c.matches(f) {
			out = append(out, f)
		}
	}
	return out
}
