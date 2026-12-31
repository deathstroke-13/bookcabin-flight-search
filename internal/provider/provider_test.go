package provider

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"bookcabin-flight-search/internal/flight"
)

func parseFixture(t *testing.T, file string, parse func([]byte) (Result, error)) map[string]flight.Flight {
	t.Helper()
	body, err := mockData.ReadFile("mockdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	res, err := parse(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rejected) > 0 {
		t.Fatalf("rejected: %v", res.Rejected)
	}
	byNumber := map[string]flight.Flight{}
	for _, f := range res.Flights {
		byNumber[f.Number] = f
	}
	return byNumber
}

func TestFixturesNormalize(t *testing.T) {
	type want struct {
		departs, arrives string
		minutes, stops   int
		price            int64
		warnings         int
	}
	tests := []struct {
		file  string
		parse func([]byte) (Result, error)
		want  map[string]want
	}{
		{"garuda_indonesia_search_response.json", parseGaruda, map[string]want{
			"GA400": {"06:00 WIB", "08:50 WITA", 110, 0, 1250000, 0},
			"GA410": {"09:30 WIB", "12:25 WITA", 115, 0, 1450000, 0},
			// Top level says CGK-SUB, 0 stops; the segments continue to DPS.
			"GA315": {"14:00 WIB", "18:45 WITA", 225, 1, 1850000, 2},
		}},
		{"lion_air_search_response.json", parseLion, map[string]want{
			"JT740": {"05:30 WIB", "08:15 WITA", 105, 0, 950000, 0},
			"JT742": {"11:45 WIB", "14:35 WITA", 110, 0, 890000, 0},
			"JT650": {"16:20 WIB", "21:10 WITA", 230, 1, 780000, 0},
		}},
		{"batik_air_search_response.json", parseBatik, map[string]want{
			"ID6514": {"07:15 WIB", "10:00 WITA", 105, 0, 1100000, 0},
			"ID6520": {"13:30 WIB", "16:20 WITA", 110, 0, 1180000, 0},
			// travelTime says 3h 5m, the timestamps say 4h 5m.
			"ID7042": {"18:45 WIB", "23:50 WITA", 245, 1, 950000, 1},
		}},
		{"airasia_search_response.json", parseAirAsia, map[string]want{
			"QZ520":  {"04:45 WIB", "07:25 WITA", 100, 0, 650000, 0},
			"QZ524":  {"10:00 WIB", "12:45 WITA", 105, 0, 720000, 0},
			"QZ532":  {"19:30 WIB", "22:10 WITA", 100, 0, 595000, 0},
			"QZ7250": {"15:15 WIB", "20:35 WITA", 260, 1, 485000, 0},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			flights := parseFixture(t, tt.file, tt.parse)
			if len(flights) != len(tt.want) {
				t.Fatalf("got %d flights, want %d", len(flights), len(tt.want))
			}
			for number, w := range tt.want {
				f := flights[number]
				got := want{
					f.Departure.Time.Format("15:04 MST"), f.Arrival.Time.Format("15:04 MST"),
					int(f.Duration.Minutes()), f.Stops, f.Price.Amount, len(f.Warnings),
				}
				if got != w {
					t.Errorf("%s: got %+v, want %+v (warnings %q)", number, got, w, f.Warnings)
				}
				if f.Departure.Airport != "CGK" || f.Arrival.Airport != "DPS" || f.Cabin != flight.Economy {
					t.Errorf("%s: route or cabin wrong: %+v", number, f)
				}
			}
		})
	}
}

func TestBaggageAndOptionalFields(t *testing.T) {
	batik := parseFixture(t, "batik_air_search_response.json", parseBatik)["ID6514"]
	if batik.Baggage != (flight.Baggage{CarryOn: "7 kg", Checked: "20 kg"}) {
		t.Errorf("batik baggage = %+v", batik.Baggage)
	}
	garuda := parseFixture(t, "garuda_indonesia_search_response.json", parseGaruda)["GA315"]
	if garuda.Amenities == nil || len(garuda.Amenities) != 0 {
		t.Errorf("missing amenities should be an empty list, got %#v", garuda.Amenities)
	}
	air := parseFixture(t, "airasia_search_response.json", parseAirAsia)["QZ7250"]
	if air.Aircraft != "" || air.AirlineCode != "QZ" {
		t.Errorf("airasia aircraft %q, code %q", air.Aircraft, air.AirlineCode)
	}
}

func TestBadRecordsAreRejectedIndividually(t *testing.T) {
	const good = `{"flight_code":"QZ1","airline":"AirAsia","from_airport":"CGK","to_airport":"DPS",
		"depart_time":"2025-12-15T04:45:00+07:00","arrive_time":"2025-12-15T07:25:00+08:00",
		"direct_flight":true,"price_idr":650000,"seats":1,"cabin_class":"economy"}`
	tests := map[string]string{
		"wrong type":            strings.Replace(good, `650000`, `"free"`, 1),
		"zero price":            strings.Replace(good, `650000`, `0`, 1),
		"unknown airport":       strings.Replace(good, `"DPS"`, `"XXX"`, 1),
		"bad cabin":             strings.Replace(good, `"economy"`, `"hold"`, 1),
		"missing flight number": strings.Replace(good, `"flight_code":"QZ1"`, `"flight_code":""`, 1),
		// 07:25 local looks later than 07:00 local, but is 06:25 in Jakarta.
		"arrives before departing": strings.Replace(good, `T04:45`, `T07:00`, 1),
	}
	for name, bad := range tests {
		t.Run(name, func(t *testing.T) {
			res, err := parseAirAsia([]byte(`{"status":"ok","flights":[` + bad + `,` + good + `]}`))
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Flights) != 1 || len(res.Rejected) != 1 {
				t.Fatalf("got %d flights and %d rejected, want 1 and 1", len(res.Flights), len(res.Rejected))
			}
		})
	}
}

func TestErrorPayloads(t *testing.T) {
	for name, tt := range map[string]struct {
		parse func([]byte) (Result, error)
		body  string
	}{
		"garuda":  {parseGaruda, `{"status":"error"}`},
		"lion":    {parseLion, `{"success":false}`},
		"batik":   {parseBatik, `{"code":500,"message":"down"}`},
		"airasia": {parseAirAsia, `<html>`},
	} {
		if _, err := tt.parse([]byte(tt.body)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

// scripted returns errs in order, then succeeds.
type scripted struct {
	errs  []error
	calls int
	hang  bool
}

func (s *scripted) Name() string { return "scripted" }
func (s *scripted) Search(ctx context.Context, _ flight.Query) (Result, error) {
	s.calls++
	if s.hang {
		<-ctx.Done()
		return Result{}, ctx.Err()
	}
	if s.calls <= len(s.errs) {
		return Result{}, s.errs[s.calls-1]
	}
	return Result{}, nil
}

func testPolicy() Policy {
	return Policy{AttemptTimeout: 10 * time.Millisecond, MaxAttempts: 3, BaseBackoff: time.Millisecond, MaxBackoff: 5 * time.Millisecond, RatePerSecond: 1000, Burst: 10}
}

func TestRetry(t *testing.T) {
	down := ErrUnavailable
	tests := []struct {
		name      string
		provider  *scripted
		wantCalls int
		wantErr   error
	}{
		{"recovers", &scripted{errs: []error{down, down}}, 3, nil},
		{"gives up", &scripted{errs: []error{down, down, down, down}}, 3, ErrUnavailable},
		{"does not retry bad payloads", &scripted{errs: []error{ErrInvalidResponse}}, 1, ErrInvalidResponse},
		{"retries attempt timeouts", &scripted{hang: true}, 3, context.DeadlineExceeded},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Protect(tt.provider, testPolicy()).Search(context.Background(), flight.Query{})
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("err = %v, want %v", err, tt.wantErr)
			}
			if tt.provider.calls != tt.wantCalls {
				t.Errorf("calls = %d, want %d", tt.provider.calls, tt.wantCalls)
			}
		})
	}
}

func TestBackoffGrowsAndIsCapped(t *testing.T) {
	p := &protected{policy: Policy{BaseBackoff: 100 * time.Millisecond, MaxBackoff: 300 * time.Millisecond}}
	for attempt, ceiling := range map[int]time.Duration{1: 100, 2: 200, 3: 300, 60: 300, 70: 300} {
		ceiling *= time.Millisecond
		if d := p.backoff(attempt); d < ceiling/2 || d > ceiling {
			t.Errorf("backoff(%d) = %v, want between %v and %v", attempt, d, ceiling/2, ceiling)
		}
	}
}

func TestTokenBucket(t *testing.T) {
	b := newTokenBucket(50, 2) // one token per 20ms after a burst of 2
	start := time.Now()
	for range 4 {
		if err := b.wait(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(start); d < 35*time.Millisecond {
		t.Errorf("4 calls took %v, want about 40ms", d)
	}

	slow := newTokenBucket(0.1, 1)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := slow.wait(ctx); err != nil {
		t.Fatal(err)
	}
	start = time.Now()
	if err := slow.wait(ctx); !errors.Is(err, ErrRateLimited) {
		t.Errorf("err = %v, want ErrRateLimited", err)
	}
	if time.Since(start) > 100*time.Millisecond {
		t.Error("a hopeless wait should fail immediately")
	}
}
