package provider

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"bookcabin-flight-search/internal/flight"
)

const BatikName = "Batik Air"

// batikTime is RFC 3339 except that the offset has no colon (+0700).
const batikTime = "2006-01-02T15:04:05-0700"

func NewBatik(t Transport) Provider { return client{BatikName, t, parseBatik} }

type batikFlight struct {
	FlightNumber  string `json:"flightNumber"`
	AirlineName   string `json:"airlineName"`
	AirlineIATA   string `json:"airlineIATA"`
	Origin        string `json:"origin"`
	Destination   string `json:"destination"`
	Departure     string `json:"departureDateTime"`
	Arrival       string `json:"arrivalDateTime"`
	TravelTime    string `json:"travelTime"`
	NumberOfStops int    `json:"numberOfStops"`
	Connections   []struct {
		StopAirport  string `json:"stopAirport"`
		StopDuration string `json:"stopDuration"`
	} `json:"connections"`
	Fare struct {
		TotalPrice   int64  `json:"totalPrice"`
		CurrencyCode string `json:"currencyCode"`
		Class        string `json:"class"`
	} `json:"fare"`
	SeatsAvailable  int      `json:"seatsAvailable"`
	AircraftModel   string   `json:"aircraftModel"`
	BaggageInfo     string   `json:"baggageInfo"`
	OnboardServices []string `json:"onboardServices"`
}

func parseBatik(body []byte) (Result, error) {
	var resp struct {
		Code    int               `json:"code"`
		Message string            `json:"message"`
		Results []json.RawMessage `json:"results"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return Result{}, err
	}
	if resp.Code != 200 {
		return Result{}, fmt.Errorf("code %d: %s", resp.Code, resp.Message)
	}
	return convertAll(resp.Results, convertBatik), nil
}

func convertBatik(b batikFlight) (flight.Flight, error) {
	departs, err := time.Parse(batikTime, b.Departure)
	if err != nil {
		return flight.Flight{}, fmt.Errorf("flight %q departure: %w", b.FlightNumber, err)
	}
	arrives, err := time.Parse(batikTime, b.Arrival)
	if err != nil {
		return flight.Flight{}, fmt.Errorf("flight %q arrival: %w", b.FlightNumber, err)
	}

	d := draft{
		provider:    BatikName,
		airlineName: b.AirlineName,
		airlineCode: b.AirlineIATA,
		number:      b.FlightNumber,
		origin:      b.Origin,
		destination: b.Destination,
		departs:     departs,
		arrives:     arrives,
		reported:    parseHM(b.TravelTime),
		stops:       b.NumberOfStops,
		amount:      b.Fare.TotalPrice,
		currency:    b.Fare.CurrencyCode,
		seats:       b.SeatsAvailable,
		cabin:       b.Fare.Class,
		aircraft:    b.AircraftModel,
		amenities:   b.OnboardServices,
	}
	for _, c := range b.Connections {
		d.layovers = append(d.layovers, flight.Layover{Airport: c.StopAirport, Duration: parseHM(c.StopDuration)})
	}
	// "7kg cabin, 20kg checked"
	for _, part := range strings.Split(b.BaggageInfo, ",") {
		part = strings.Replace(strings.TrimSpace(part), "kg", " kg", 1)
		if v, ok := strings.CutSuffix(part, " cabin"); ok {
			d.baggage.CarryOn = v
		} else if v, ok := strings.CutSuffix(part, " checked"); ok {
			d.baggage.Checked = v
		}
	}
	return d.build()
}

// parseHM reads "1h 45m". These values are informational, so an unreadable one
// becomes zero (unknown) instead of rejecting the flight.
func parseHM(s string) time.Duration {
	d, err := time.ParseDuration(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		return 0
	}
	return d
}
