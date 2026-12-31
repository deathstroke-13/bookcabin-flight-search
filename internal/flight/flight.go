// Package flight is the provider-independent domain model. It knows nothing
// about JSON, HTTP or any airline's payload.
package flight

import (
	"strings"
	"time"
)

type Flight struct {
	ID             string
	Provider       string
	AirlineName    string
	AirlineCode    string
	Number         string
	Departure      Point
	Arrival        Point
	Duration       time.Duration // gate to gate, layovers included
	Stops          int
	Layovers       []Layover
	Price          Money
	AvailableSeats int
	Cabin          Cabin
	Aircraft       string // empty when the provider does not say
	Amenities      []string
	Baggage        Baggage

	// Warnings describe provider data that contradicts itself but is still usable.
	Warnings []string
	// OtherOffers are pricier offers for this same flight from other providers.
	OtherOffers []Offer
	// Score is the best-value score, 0-100, higher is better.
	Score float64
}

// Point is a departure or arrival. Time is always in the airport's own zone.
type Point struct {
	Airport string
	City    string
	Time    time.Time
}

type Layover struct {
	Airport  string
	Duration time.Duration
}

type Money struct {
	Amount   int64
	Currency string
}

type Baggage struct {
	CarryOn string
	Checked string
}

type Offer struct {
	Provider       string
	Price          Money
	AvailableSeats int
}

// Query is what providers are asked for.
type Query struct {
	Origin      string
	Destination string
	Date        string // YYYY-MM-DD, local to the origin airport
	Passengers  int
	Cabin       Cabin
}

// Matches reports whether f satisfies q. Providers are not trusted to have
// applied the query themselves.
func (q Query) Matches(f Flight) bool {
	return f.Departure.Airport == q.Origin &&
		f.Arrival.Airport == q.Destination &&
		f.Departure.Time.Format(time.DateOnly) == q.Date &&
		f.Cabin == q.Cabin &&
		f.AvailableSeats >= q.Passengers
}

type Cabin string

const (
	Economy        Cabin = "economy"
	PremiumEconomy Cabin = "premium_economy"
	Business       Cabin = "business"
	First          Cabin = "first"
)

// Cabins lists every cabin class, cheapest first.
func Cabins() []Cabin { return []Cabin{Economy, PremiumEconomy, Business, First} }

// ParseCabin accepts cabin names and the IATA one-letter class codes.
func ParseCabin(s string) (Cabin, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "economy", "y":
		return Economy, true
	case "premium_economy", "premium economy", "w":
		return PremiumEconomy, true
	case "business", "c":
		return Business, true
	case "first", "f":
		return First, true
	}
	return "", false
}
