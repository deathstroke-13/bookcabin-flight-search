package provider

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"bookcabin-flight-search/internal/airport"
	"bookcabin-flight-search/internal/flight"
)

// durationTolerance absorbs rounding such as AirAsia's 1.67 hours.
const durationTolerance = 2 * time.Minute

const unspecified = "Not specified"

// draft is a provider record after parsing but before validation.
type draft struct {
	provider    string
	airlineName string
	airlineCode string
	number      string
	origin      string
	destination string
	departs     time.Time
	arrives     time.Time
	// reported is the provider's own duration, used only as a cross-check.
	reported  time.Duration
	stops     int
	layovers  []flight.Layover
	amount    int64
	currency  string
	seats     int
	cabin     string
	aircraft  string
	amenities []string
	baggage   flight.Baggage
	warnings  []string
}

// build applies the validation and normalization rules shared by all providers.
func (d draft) build() (flight.Flight, error) {
	var errs []error
	fail := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	number := strings.ToUpper(strings.ReplaceAll(d.number, " ", ""))
	if len(number) < 3 {
		fail("invalid flight number %q", d.number)
	}
	from, ok := airport.Lookup(d.origin)
	if !ok {
		fail("unknown origin airport %q", d.origin)
	}
	to, ok := airport.Lookup(d.destination)
	if !ok {
		fail("unknown destination airport %q", d.destination)
	}
	if !d.arrives.After(d.departs) {
		fail("arrival %s is not after departure %s", d.arrives.Format(time.RFC3339), d.departs.Format(time.RFC3339))
	}
	if d.amount <= 0 {
		fail("invalid price %d", d.amount)
	}
	if d.currency != "IDR" {
		// Comparing or sorting mixed currencies would be silently wrong.
		fail("unsupported currency %q", d.currency)
	}
	cabin, ok := flight.ParseCabin(d.cabin)
	if !ok {
		fail("unknown cabin class %q", d.cabin)
	}
	if d.seats < 0 || d.stops < 0 {
		fail("negative seats or stops")
	}
	if len(errs) > 0 {
		return flight.Flight{}, fmt.Errorf("flight %q: %w", d.number, errors.Join(errs...))
	}

	// Timestamps carry an offset or zone, so elapsed time is exact. The
	// provider's own figure is only compared against it.
	elapsed := d.arrives.Sub(d.departs)
	warnings := d.warnings
	if diff := (elapsed - d.reported).Abs(); d.reported > 0 && diff > durationTolerance {
		warnings = append(warnings, fmt.Sprintf(
			"provider reports a duration of %d minutes but its timestamps give %d; timestamps used",
			int(d.reported.Minutes()), int(elapsed.Minutes())))
	}

	code := strings.ToUpper(d.airlineCode)
	if code == "" {
		code = number[:2]
	}
	amenities := make([]string, 0, len(d.amenities))
	for _, a := range d.amenities {
		amenities = append(amenities, strings.ToLower(a))
	}
	if d.baggage.CarryOn == "" {
		d.baggage.CarryOn = unspecified
	}
	if d.baggage.Checked == "" {
		d.baggage.Checked = unspecified
	}

	return flight.Flight{
		ID:             number + "_" + strings.ReplaceAll(d.provider, " ", ""),
		Provider:       d.provider,
		AirlineName:    d.airlineName,
		AirlineCode:    code,
		Number:         number,
		Departure:      flight.Point{Airport: from.Code, City: from.City, Time: d.departs.In(from.Location)},
		Arrival:        flight.Point{Airport: to.Code, City: to.City, Time: d.arrives.In(to.Location)},
		Duration:       elapsed,
		Stops:          max(d.stops, len(d.layovers)),
		Layovers:       d.layovers,
		Price:          flight.Money{Amount: d.amount, Currency: d.currency},
		AvailableSeats: d.seats,
		Cabin:          cabin,
		Aircraft:       d.aircraft,
		Amenities:      amenities,
		Baggage:        d.baggage,
		Warnings:       warnings,
	}, nil
}

func minutes(n int) time.Duration { return time.Duration(n) * time.Minute }
