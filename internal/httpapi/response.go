package httpapi

import (
	"fmt"
	"strconv"
	"time"

	"bookcabin-flight-search/internal/flight"
	"bookcabin-flight-search/internal/search"
)

// The field names and layout follow the supplied expected_result.json.
// Fields marked "extra" are additions to that format.

type legResponse struct {
	SearchCriteria criteriaResponse `json:"search_criteria"`
	Metadata       metadataResponse `json:"metadata"`
	Flights        []flightResponse `json:"flights"`
}

type searchResponse struct {
	legResponse
	ReturnTrip *legResponse `json:"return_trip,omitempty"` // extra
}

type multiCityResponse struct {
	Legs []legResponse `json:"legs"`
}

type criteriaResponse struct {
	Origin        string `json:"origin"`
	Destination   string `json:"destination"`
	DepartureDate string `json:"departure_date"`
	Passengers    int    `json:"passengers"`
	CabinClass    string `json:"cabin_class"`
}

type metadataResponse struct {
	TotalResults       int               `json:"total_results"`
	ProvidersQueried   int               `json:"providers_queried"`
	ProvidersSucceeded int               `json:"providers_succeeded"`
	ProvidersFailed    int               `json:"providers_failed"`
	SearchTimeMS       int64             `json:"search_time_ms"`
	CacheHit           bool              `json:"cache_hit"`
	ProviderErrors     []providerFailure `json:"provider_errors,omitempty"`  // extra
	RejectedFlights    int               `json:"rejected_flights,omitempty"` // extra
}

type providerFailure struct {
	Provider string `json:"provider"`
	Reason   string `json:"reason"`
}

type flightResponse struct {
	ID             string            `json:"id"`
	Provider       string            `json:"provider"`
	Airline        airlineResponse   `json:"airline"`
	FlightNumber   string            `json:"flight_number"`
	Departure      pointResponse     `json:"departure"`
	Arrival        pointResponse     `json:"arrival"`
	Duration       durationResponse  `json:"duration"`
	Stops          int               `json:"stops"`
	Price          priceResponse     `json:"price"`
	AvailableSeats int               `json:"available_seats"`
	CabinClass     string            `json:"cabin_class"`
	Aircraft       *string           `json:"aircraft"`
	Amenities      []string          `json:"amenities"`
	Baggage        baggageResponse   `json:"baggage"`
	BestValueScore float64           `json:"best_value_score"`        // extra
	Layovers       []layoverResponse `json:"layovers,omitempty"`      // extra
	OtherOffers    []offerResponse   `json:"other_offers,omitempty"`  // extra
	DataWarnings   []string          `json:"data_warnings,omitempty"` // extra
}

type airlineResponse struct {
	Name string `json:"name"`
	Code string `json:"code"`
}

type pointResponse struct {
	Airport   string `json:"airport"`
	City      string `json:"city"`
	Datetime  string `json:"datetime"`
	Timestamp int64  `json:"timestamp"`
	Timezone  string `json:"timezone"` // extra: WIB, WITA or WIT
}

type durationResponse struct {
	TotalMinutes int    `json:"total_minutes"`
	Formatted    string `json:"formatted"`
}

type priceResponse struct {
	Amount    int64  `json:"amount"`
	Currency  string `json:"currency"`
	Formatted string `json:"formatted"` // extra
}

type baggageResponse struct {
	CarryOn string `json:"carry_on"`
	Checked string `json:"checked"`
}

type layoverResponse struct {
	Airport         string `json:"airport"`
	DurationMinutes int    `json:"duration_minutes"`
}

type offerResponse struct {
	Provider       string        `json:"provider"`
	Price          priceResponse `json:"price"`
	AvailableSeats int           `json:"available_seats"`
}

func newLeg(r search.Result) legResponse {
	leg := legResponse{
		SearchCriteria: criteriaResponse{
			Origin:        r.Query.Origin,
			Destination:   r.Query.Destination,
			DepartureDate: r.Query.Date,
			Passengers:    r.Query.Passengers,
			CabinClass:    string(r.Query.Cabin),
		},
		Metadata: metadataResponse{
			TotalResults:       len(r.Flights),
			ProvidersQueried:   r.Queried,
			ProvidersSucceeded: r.Queried - len(r.Failures),
			ProvidersFailed:    len(r.Failures),
			SearchTimeMS:       r.Elapsed.Milliseconds(),
			CacheHit:           r.CacheHit,
			RejectedFlights:    r.Rejected,
		},
		Flights: make([]flightResponse, 0, len(r.Flights)),
	}
	for _, f := range r.Failures {
		leg.Metadata.ProviderErrors = append(leg.Metadata.ProviderErrors, providerFailure{f.Provider, f.Reason})
	}
	for _, f := range r.Flights {
		leg.Flights = append(leg.Flights, newFlight(f))
	}
	return leg
}

func newFlight(f flight.Flight) flightResponse {
	out := flightResponse{
		ID:             f.ID,
		Provider:       f.Provider,
		Airline:        airlineResponse{f.AirlineName, f.AirlineCode},
		FlightNumber:   f.Number,
		Departure:      newPoint(f.Departure),
		Arrival:        newPoint(f.Arrival),
		Duration:       durationResponse{int(f.Duration.Minutes()), formatDuration(f.Duration)},
		Stops:          f.Stops,
		Price:          newPrice(f.Price),
		AvailableSeats: f.AvailableSeats,
		CabinClass:     string(f.Cabin),
		Amenities:      f.Amenities,
		Baggage:        baggageResponse{f.Baggage.CarryOn, f.Baggage.Checked},
		BestValueScore: f.Score,
		DataWarnings:   f.Warnings,
	}
	if f.Aircraft != "" {
		out.Aircraft = &f.Aircraft
	}
	for _, l := range f.Layovers {
		out.Layovers = append(out.Layovers, layoverResponse{l.Airport, int(l.Duration.Minutes())})
	}
	for _, o := range f.OtherOffers {
		out.OtherOffers = append(out.OtherOffers, offerResponse{o.Provider, newPrice(o.Price), o.AvailableSeats})
	}
	return out
}

func newPoint(p flight.Point) pointResponse {
	zone, _ := p.Time.Zone()
	return pointResponse{
		Airport:   p.Airport,
		City:      p.City,
		Datetime:  p.Time.Format(time.RFC3339),
		Timestamp: p.Time.Unix(),
		Timezone:  zone,
	}
}

func newPrice(m flight.Money) priceResponse {
	return priceResponse{m.Amount, m.Currency, formatIDR(m.Amount)}
}

func formatDuration(d time.Duration) string {
	return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
}

// formatIDR uses the Indonesian convention: Rp 1.250.000
func formatIDR(amount int64) string {
	s := strconv.FormatInt(amount, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	return "Rp " + s
}
