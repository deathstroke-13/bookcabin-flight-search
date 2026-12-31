package httpapi

import (
	"fmt"
	"strings"
	"time"

	"bookcabin-flight-search/internal/airport"
	"bookcabin-flight-search/internal/flight"
	"bookcabin-flight-search/internal/search"
)

const (
	maxPassengers = 9
	minSegments   = 2
	maxSegments   = 6

	defaultCabin = flight.Economy
	defaultSort  = search.BestValue
)

type searchRequest struct {
	Origin        string  `json:"origin"`
	Destination   string  `json:"destination"`
	DepartureDate string  `json:"departureDate"`
	ReturnDate    *string `json:"returnDate"`
	commonRequest
}

type multiCityRequest struct {
	Segments []segmentRequest `json:"segments"`
	commonRequest
}

type segmentRequest struct {
	Origin        string `json:"origin"`
	Destination   string `json:"destination"`
	DepartureDate string `json:"departureDate"`
}

type commonRequest struct {
	Passengers *int           `json:"passengers"`
	CabinClass string         `json:"cabinClass"`
	Filters    *filterRequest `json:"filters"`
	SortBy     search.Sort    `json:"sortBy"`
}

type filterRequest struct {
	MinPrice           *int64         `json:"minPrice"`
	MaxPrice           *int64         `json:"maxPrice"`
	MaxStops           *int           `json:"maxStops"`
	Airlines           []string       `json:"airlines"`
	DepartureTime      *windowRequest `json:"departureTime"`
	ArrivalTime        *windowRequest `json:"arrivalTime"`
	MinDurationMinutes *int           `json:"minDurationMinutes"`
	MaxDurationMinutes *int           `json:"maxDurationMinutes"`
}

type windowRequest struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// problems collects every validation error so clients can fix them in one go.
type problems []fieldError

func (p *problems) add(field, format string, args ...any) {
	*p = append(*p, fieldError{field, fmt.Sprintf(format, args...)})
}

// legs returns one search for a one-way trip and two for a round trip.
func (r searchRequest) legs() ([]search.Criteria, problems) {
	var p problems
	common := r.common(&p)
	out := common
	leg(&out.Query, segmentRequest{r.Origin, r.Destination, r.DepartureDate}, "", &p)
	legs := []search.Criteria{out}

	if r.ReturnDate != nil {
		back := common
		back.Query.Origin, back.Query.Destination = out.Query.Destination, out.Query.Origin
		back.Query.Date = parseDate(*r.ReturnDate, "returnDate", &p)
		if back.Query.Date != "" && back.Query.Date < out.Query.Date {
			p.add("returnDate", "must not be before departureDate")
		}
		legs = append(legs, back)
	}
	return legs, p
}

func (r multiCityRequest) legs() ([]search.Criteria, problems) {
	var p problems
	common := r.common(&p)
	if n := len(r.Segments); n < minSegments || n > maxSegments {
		p.add("segments", "must contain %d to %d segments", minSegments, maxSegments)
		return nil, p
	}
	legs := make([]search.Criteria, len(r.Segments))
	for i, s := range r.Segments {
		prefix := fmt.Sprintf("segments[%d].", i)
		legs[i] = common
		leg(&legs[i].Query, s, prefix, &p)
		if i > 0 && legs[i].Query.Date != "" && legs[i].Query.Date < legs[i-1].Query.Date {
			p.add(prefix+"departureDate", "must not be before the previous segment")
		}
	}
	return legs, p
}

func leg(q *flight.Query, s segmentRequest, prefix string, p *problems) {
	q.Origin = parseAirport(s.Origin, prefix+"origin", p)
	q.Destination = parseAirport(s.Destination, prefix+"destination", p)
	q.Date = parseDate(s.DepartureDate, prefix+"departureDate", p)
	if q.Origin != "" && q.Origin == q.Destination {
		p.add(prefix+"destination", "must differ from origin")
	}
}

// common validates the fields shared by all kinds of search.
func (r commonRequest) common(p *problems) search.Criteria {
	c := search.Criteria{Sort: defaultSort}
	c.Query.Passengers = 1
	c.Query.Cabin = defaultCabin

	if r.Passengers != nil {
		c.Query.Passengers = *r.Passengers
		if *r.Passengers < 1 || *r.Passengers > maxPassengers {
			p.add("passengers", "must be between 1 and %d", maxPassengers)
		}
	}
	if r.CabinClass != "" {
		cabin, ok := flight.ParseCabin(r.CabinClass)
		if !ok {
			p.add("cabinClass", "must be economy, premium_economy, business or first")
		}
		c.Query.Cabin = cabin
	}
	if r.SortBy != "" {
		c.Sort = r.SortBy
		if !r.SortBy.Valid() {
			p.add("sortBy", "unknown sort order %q", r.SortBy)
		}
	}
	if r.Filters != nil {
		c.Filter = r.Filters.parse(p)
	}
	return c
}

func (r filterRequest) parse(p *problems) search.Filter {
	checkRange(r.MinPrice, r.MaxPrice, "filters.minPrice", "filters.maxPrice", p)
	checkRange(r.MinDurationMinutes, r.MaxDurationMinutes, "filters.minDurationMinutes", "filters.maxDurationMinutes", p)
	if r.MaxStops != nil && *r.MaxStops < 0 {
		p.add("filters.maxStops", "must not be negative")
	}
	return search.Filter{
		MinPrice:    r.MinPrice,
		MaxPrice:    r.MaxPrice,
		MaxStops:    r.MaxStops,
		Airlines:    r.Airlines,
		Departure:   r.DepartureTime.parse("filters.departureTime", p),
		Arrival:     r.ArrivalTime.parse("filters.arrivalTime", p),
		MinDuration: toDuration(r.MinDurationMinutes),
		MaxDuration: toDuration(r.MaxDurationMinutes),
	}
}

func checkRange[T int | int64](lo, hi *T, loField, hiField string, p *problems) {
	if lo != nil && *lo < 0 {
		p.add(loField, "must not be negative")
	}
	if hi != nil && *hi < 0 {
		p.add(hiField, "must not be negative")
	}
	if lo != nil && hi != nil && *lo > *hi {
		p.add(loField, "must not be greater than the maximum")
	}
}

func toDuration(minutes *int) *time.Duration {
	if minutes == nil {
		return nil
	}
	d := time.Duration(*minutes) * time.Minute
	return &d
}

func (w *windowRequest) parse(field string, p *problems) *search.Window {
	if w == nil {
		return nil
	}
	clock := func(value, name string, fallback int) int {
		if value == "" {
			return fallback
		}
		t, err := time.Parse("15:04", value)
		if err != nil {
			p.add(field+"."+name, "must be a time in HH:MM format")
			return fallback
		}
		return t.Hour()*60 + t.Minute()
	}
	return &search.Window{From: clock(w.From, "from", 0), To: clock(w.To, "to", 24*60-1)}
}

func parseAirport(code, field string, p *problems) string {
	if strings.TrimSpace(code) == "" {
		p.add(field, "is required")
		return ""
	}
	a, ok := airport.Lookup(code)
	if !ok {
		p.add(field, "unsupported airport %q", code)
	}
	return a.Code
}

// parseDate does not reject past dates, because the supplied fixtures are for
// 2025-12-15. A live system should.
func parseDate(value, field string, p *problems) string {
	if value == "" {
		p.add(field, "is required")
		return ""
	}
	if _, err := time.Parse(time.DateOnly, value); err != nil {
		p.add(field, "must be a date in YYYY-MM-DD format")
		return ""
	}
	return value
}
