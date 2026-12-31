package search

import (
	"cmp"
	"math"
	"slices"
	"time"

	"bookcabin-flight-search/internal/flight"
)

// Best-value weights. They add up to 1, half for price and half for convenience.
const (
	priceWeight    = 0.5
	durationWeight = 0.3
	stopsWeight    = 0.2
)

// score returns a copy of flights with Score set. Each part is a ratio
// against the best flight on offer:
//
//	100 * (0.5*cheapest/price + 0.3*shortest/duration + 0.2/(1+stops))
//
// Ratios are used instead of min-max scaling because one very expensive
// flight would otherwise squash the differences between all the others.
func score(flights []flight.Flight) []flight.Flight {
	out := slices.Clone(flights)
	if len(out) == 0 {
		return out
	}
	cheapest, shortest := out[0].Price.Amount, out[0].Duration
	for _, f := range out {
		cheapest = min(cheapest, f.Price.Amount)
		shortest = min(shortest, f.Duration)
	}
	for i, f := range out {
		s := priceWeight*float64(cheapest)/float64(f.Price.Amount) +
			durationWeight*float64(shortest)/float64(f.Duration) +
			stopsWeight/float64(1+f.Stops)
		out[i].Score = math.Round(s*1000) / 10
	}
	return out
}

type Sort string

const (
	BestValue     Sort = "best_value"
	PriceAsc      Sort = "price_asc"
	PriceDesc     Sort = "price_desc"
	DurationAsc   Sort = "duration_asc"
	DurationDesc  Sort = "duration_desc"
	DepartureAsc  Sort = "departure_asc"
	DepartureDesc Sort = "departure_desc"
	ArrivalAsc    Sort = "arrival_asc"
	ArrivalDesc   Sort = "arrival_desc"
)

// Sorts lists every sort order, in the order a client should show them.
func Sorts() []Sort {
	return []Sort{BestValue, PriceAsc, PriceDesc, DurationAsc, DurationDesc,
		DepartureAsc, DepartureDesc, ArrivalAsc, ArrivalDesc}
}

type compareFunc = func(a, b flight.Flight) int

var comparers = map[Sort]compareFunc{
	BestValue:     func(a, b flight.Flight) int { return cmp.Compare(b.Score, a.Score) },
	PriceAsc:      byPrice,
	PriceDesc:     reverse(byPrice),
	DurationAsc:   byDuration,
	DurationDesc:  reverse(byDuration),
	DepartureAsc:  byDeparture,
	DepartureDesc: reverse(byDeparture),
	ArrivalAsc:    byArrival,
	ArrivalDesc:   reverse(byArrival),
}

func (s Sort) Valid() bool { return comparers[s] != nil }

// sortFlights sorts in place. Ties go to the cheaper flight, then to the ID,
// so the same request always returns the same order.
func sortFlights(flights []flight.Flight, s Sort) {
	primary := comparers[s]
	slices.SortFunc(flights, func(a, b flight.Flight) int {
		return cmp.Or(primary(a, b), byPrice(a, b), cmp.Compare(a.ID, b.ID))
	})
}

func byPrice(a, b flight.Flight) int     { return cmp.Compare(a.Price.Amount, b.Price.Amount) }
func byDuration(a, b flight.Flight) int  { return cmp.Compare(a.Duration, b.Duration) }
func byDeparture(a, b flight.Flight) int { return compareTime(a.Departure.Time, b.Departure.Time) }
func byArrival(a, b flight.Flight) int   { return compareTime(a.Arrival.Time, b.Arrival.Time) }

func compareTime(a, b time.Time) int { return a.Compare(b) }

func reverse(f compareFunc) compareFunc {
	return func(a, b flight.Flight) int { return f(b, a) }
}
