package provider

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"bookcabin-flight-search/internal/flight"
)

const AirAsiaName = "AirAsia"

func NewAirAsia(t Transport) Provider { return client{AirAsiaName, t, parseAirAsia} }

type airAsiaFlight struct {
	FlightCode    string    `json:"flight_code"`
	Airline       string    `json:"airline"`
	FromAirport   string    `json:"from_airport"`
	ToAirport     string    `json:"to_airport"`
	DepartTime    time.Time `json:"depart_time"`
	ArriveTime    time.Time `json:"arrive_time"`
	DurationHours float64   `json:"duration_hours"`
	DirectFlight  bool      `json:"direct_flight"`
	Stops         []struct {
		Airport         string `json:"airport"`
		WaitTimeMinutes int    `json:"wait_time_minutes"`
	} `json:"stops"`
	PriceIDR    int64  `json:"price_idr"`
	Seats       int    `json:"seats"`
	CabinClass  string `json:"cabin_class"`
	BaggageNote string `json:"baggage_note"`
}

func parseAirAsia(body []byte) (Result, error) {
	var resp struct {
		Status  string            `json:"status"`
		Flights []json.RawMessage `json:"flights"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return Result{}, err
	}
	if resp.Status != "ok" {
		return Result{}, fmt.Errorf("status %q", resp.Status)
	}
	return convertAll(resp.Flights, convertAirAsia), nil
}

func convertAirAsia(a airAsiaFlight) (flight.Flight, error) {
	d := draft{
		provider:    AirAsiaName,
		airlineName: a.Airline,
		number:      a.FlightCode, // no airline code field; build derives it from here
		origin:      a.FromAirport,
		destination: a.ToAirport,
		departs:     a.DepartTime,
		arrives:     a.ArriveTime,
		reported:    minutes(int(math.Round(a.DurationHours * 60))),
		amount:      a.PriceIDR,
		currency:    "IDR", // implied by the field name price_idr
		seats:       a.Seats,
		cabin:       a.CabinClass,
	}
	if !a.DirectFlight {
		d.stops = 1
	}
	for _, s := range a.Stops {
		d.layovers = append(d.layovers, flight.Layover{Airport: s.Airport, Duration: minutes(s.WaitTimeMinutes)})
	}
	// "Cabin baggage only, checked bags additional fee"
	carryOn, checked, _ := strings.Cut(a.BaggageNote, ",")
	d.baggage.CarryOn = strings.TrimSpace(carryOn)
	if strings.Contains(checked, "additional fee") {
		d.baggage.Checked = "Additional fee"
	} else {
		d.baggage.Checked = strings.TrimSpace(checked)
	}
	return d.build()
}
