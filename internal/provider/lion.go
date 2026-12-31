package provider

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"bookcabin-flight-search/internal/flight"
)

const LionName = "Lion Air"

func NewLion(t Transport) Provider { return client{LionName, t, parseLion} }

type lionFlight struct {
	ID      string `json:"id"`
	Carrier struct {
		Name string `json:"name"`
		IATA string `json:"iata"`
	} `json:"carrier"`
	Route struct {
		From struct {
			Code string `json:"code"`
		} `json:"from"`
		To struct {
			Code string `json:"code"`
		} `json:"to"`
	} `json:"route"`
	Schedule struct {
		Departure         string `json:"departure"`
		DepartureTimezone string `json:"departure_timezone"`
		Arrival           string `json:"arrival"`
		ArrivalTimezone   string `json:"arrival_timezone"`
	} `json:"schedule"`
	FlightTime int  `json:"flight_time"`
	IsDirect   bool `json:"is_direct"`
	StopCount  int  `json:"stop_count"`
	Layovers   []struct {
		Airport         string `json:"airport"`
		DurationMinutes int    `json:"duration_minutes"`
	} `json:"layovers"`
	Pricing struct {
		Total    int64  `json:"total"`
		Currency string `json:"currency"`
		FareType string `json:"fare_type"`
	} `json:"pricing"`
	SeatsLeft int    `json:"seats_left"`
	PlaneType string `json:"plane_type"`
	Services  struct {
		Wifi    bool `json:"wifi_available"`
		Meals   bool `json:"meals_included"`
		Baggage struct {
			Cabin string `json:"cabin"`
			Hold  string `json:"hold"`
		} `json:"baggage_allowance"`
	} `json:"services"`
}

func parseLion(body []byte) (Result, error) {
	var resp struct {
		Success bool `json:"success"`
		Data    struct {
			Flights []json.RawMessage `json:"available_flights"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return Result{}, err
	}
	if !resp.Success {
		return Result{}, errors.New("success is false")
	}
	return convertAll(resp.Data.Flights, convertLion), nil
}

func convertLion(l lionFlight) (flight.Flight, error) {
	departs, err := parseLocal(l.Schedule.Departure, l.Schedule.DepartureTimezone)
	if err != nil {
		return flight.Flight{}, fmt.Errorf("flight %q departure: %w", l.ID, err)
	}
	arrives, err := parseLocal(l.Schedule.Arrival, l.Schedule.ArrivalTimezone)
	if err != nil {
		return flight.Flight{}, fmt.Errorf("flight %q arrival: %w", l.ID, err)
	}

	d := draft{
		provider:    LionName,
		airlineName: l.Carrier.Name,
		airlineCode: l.Carrier.IATA,
		number:      l.ID,
		origin:      l.Route.From.Code,
		destination: l.Route.To.Code,
		departs:     departs,
		arrives:     arrives,
		reported:    minutes(l.FlightTime),
		stops:       l.StopCount,
		amount:      l.Pricing.Total,
		currency:    l.Pricing.Currency,
		seats:       l.SeatsLeft,
		cabin:       l.Pricing.FareType,
		aircraft:    l.PlaneType,
		baggage:     flight.Baggage{CarryOn: l.Services.Baggage.Cabin, Checked: l.Services.Baggage.Hold},
	}
	if !l.IsDirect && d.stops == 0 {
		d.stops = 1
	}
	for _, s := range l.Layovers {
		d.layovers = append(d.layovers, flight.Layover{Airport: s.Airport, Duration: minutes(s.DurationMinutes)})
	}
	if l.Services.Wifi {
		d.amenities = append(d.amenities, "wifi")
	}
	if l.Services.Meals {
		d.amenities = append(d.amenities, "meal")
	}
	return d.build()
}

// parseLocal reads Lion Air's offset-less timestamps in their named IANA zone.
func parseLocal(value, zone string) (time.Time, error) {
	if zone == "" {
		return time.Time{}, errors.New("missing time zone") // LoadLocation("") would mean UTC
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return time.Time{}, err
	}
	return time.ParseInLocation("2006-01-02T15:04:05", value, loc)
}
