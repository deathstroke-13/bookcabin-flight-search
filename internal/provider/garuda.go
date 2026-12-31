package provider

import (
	"encoding/json"
	"fmt"
	"time"

	"bookcabin-flight-search/internal/flight"
)

const GarudaName = "Garuda Indonesia"

func NewGaruda(t Transport) Provider { return client{GarudaName, t, parseGaruda} }

type garudaPoint struct {
	Airport string    `json:"airport"`
	Time    time.Time `json:"time"`
}

type garudaFlight struct {
	FlightID        string      `json:"flight_id"`
	Airline         string      `json:"airline"`
	AirlineCode     string      `json:"airline_code"`
	Departure       garudaPoint `json:"departure"`
	Arrival         garudaPoint `json:"arrival"`
	DurationMinutes int         `json:"duration_minutes"`
	Stops           int         `json:"stops"`
	Aircraft        string      `json:"aircraft"`
	Price           struct {
		Amount   int64  `json:"amount"`
		Currency string `json:"currency"`
	} `json:"price"`
	AvailableSeats int    `json:"available_seats"`
	FareClass      string `json:"fare_class"`
	Baggage        struct {
		CarryOn *int `json:"carry_on"`
		Checked *int `json:"checked"`
	} `json:"baggage"`
	Amenities []string `json:"amenities"`
	Segments  []struct {
		Departure       garudaPoint `json:"departure"`
		Arrival         garudaPoint `json:"arrival"`
		DurationMinutes int         `json:"duration_minutes"`
		LayoverMinutes  int         `json:"layover_minutes"` // wait before this segment
	} `json:"segments"`
}

func parseGaruda(body []byte) (Result, error) {
	var resp struct {
		Status  string            `json:"status"`
		Flights []json.RawMessage `json:"flights"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return Result{}, err
	}
	if resp.Status != "success" {
		return Result{}, fmt.Errorf("status %q", resp.Status)
	}
	return convertAll(resp.Flights, convertGaruda), nil
}

func convertGaruda(g garudaFlight) (flight.Flight, error) {
	d := draft{
		provider:    GarudaName,
		airlineName: g.Airline,
		airlineCode: g.AirlineCode,
		number:      g.FlightID,
		origin:      g.Departure.Airport,
		destination: g.Arrival.Airport,
		departs:     g.Departure.Time,
		arrives:     g.Arrival.Time,
		reported:    minutes(g.DurationMinutes),
		stops:       g.Stops,
		amount:      g.Price.Amount,
		currency:    g.Price.Currency,
		seats:       g.AvailableSeats,
		cabin:       g.FareClass,
		aircraft:    g.Aircraft,
		amenities:   g.Amenities,
		baggage:     flight.Baggage{CarryOn: pieces(g.Baggage.CarryOn), Checked: pieces(g.Baggage.Checked)},
	}

	// On connecting flights Garuda's top-level arrival, duration and stops
	// describe the first segment only, so the itinerary is rebuilt from segments.
	if n := len(g.Segments); n > 0 {
		first, last := g.Segments[0], g.Segments[n-1]
		d.origin, d.departs = first.Departure.Airport, first.Departure.Time
		d.destination, d.arrives = last.Arrival.Airport, last.Arrival.Time
		d.reported = 0
		for i, s := range g.Segments {
			d.reported += minutes(s.DurationMinutes + s.LayoverMinutes)
			if i == 0 {
				continue
			}
			prev := g.Segments[i-1]
			if prev.Arrival.Airport != s.Departure.Airport || s.Departure.Time.Before(prev.Arrival.Time) {
				return flight.Flight{}, fmt.Errorf("flight %q: segments %d and %d do not connect", g.FlightID, i, i+1)
			}
			d.layovers = append(d.layovers, flight.Layover{
				Airport:  s.Departure.Airport,
				Duration: s.Departure.Time.Sub(prev.Arrival.Time),
			})
		}
		if g.Stops != n-1 {
			d.stops = n - 1
			d.warnings = append(d.warnings, fmt.Sprintf(
				"provider reports %d stops but lists %d segments; segments used", g.Stops, n))
		}
	}
	return d.build()
}

func pieces(n *int) string {
	switch {
	case n == nil:
		return ""
	case *n == 1:
		return "1 piece"
	default:
		return fmt.Sprintf("%d pieces", *n)
	}
}
