package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"bookcabin-flight-search/internal/aggregator"
	"bookcabin-flight-search/internal/provider"
	"bookcabin-flight-search/internal/search"
)

const (
	searchPath = "/api/v1/flights/search"
	multiPath  = "/api/v1/flights/search/multi-city"
	oneWay     = `{"origin":"CGK","destination":"DPS","departureDate":"2025-12-15","returnDate":null,"passengers":1,"cabinClass":"economy"}`
)

// newServer wires the real stack around the mock providers.
func newServer(providers []provider.Provider) http.Handler {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	service := search.NewService(aggregator.New(providers, 2*time.Second, log),
		search.Config{CacheTTL: time.Minute, PartialCacheTTL: time.Second, CacheEntries: 10})
	return NewHandler(service, log)
}

// call posts a search. See request.
func call(t *testing.T, h http.Handler, path, body string, wantStatus int) []byte {
	t.Helper()
	return request(t, h, http.MethodPost, path, body, wantStatus)
}

// request sends a request and checks the reply against the OpenAPI document.
func request(t *testing.T, h http.Handler, method, path, body string, wantStatus int) []byte {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	if rec.Code != wantStatus {
		t.Fatalf("status %d, want %d: %s", rec.Code, wantStatus, rec.Body)
	}
	spec, err := loadSpec()
	if err != nil {
		t.Fatal(err)
	}
	reply, ok := spec.Paths[path][strings.ToLower(method)].Responses[strconv.Itoa(wantStatus)]
	if !ok {
		t.Fatalf("status %d is not documented for %s", wantStatus, path)
	}
	s := reply.Content["application/json"].Schema
	for _, problem := range spec.check(&s, rec.Body.Bytes()) {
		t.Errorf("response does not match openapi.json: %s", problem)
	}
	return rec.Body.Bytes()
}

func decode[T any](t *testing.T, body []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestOneWaySearch(t *testing.T) {
	h := newServer(provider.NewMocks(1))
	res := decode[searchResponse](t, call(t, h, searchPath, oneWay, 200))
	if res.Metadata.TotalResults != 13 || len(res.Flights) != 13 || res.Metadata.ProvidersSucceeded != 4 || res.Metadata.CacheHit {
		t.Errorf("metadata = %+v", res.Metadata)
	}
	if res.Flights[0].FlightNumber != "QZ532" {
		t.Errorf("best value = %s, want QZ532", res.Flights[0].FlightNumber)
	}
	again := decode[searchResponse](t, call(t, h, searchPath, oneWay, 200))
	if !again.Metadata.CacheHit {
		t.Error("the second search should be served from the cache")
	}
}

// TestMatchesExpectedResult compares against the flight in the supplied
// expected_result.json. Its two "timestamp" values are left out on purpose:
// they are in December 2024 and contradict the datetimes beside them.
func TestMatchesExpectedResult(t *testing.T) {
	const expected = `{"id":"QZ7250_AirAsia","provider":"AirAsia","airline":{"name":"AirAsia","code":"QZ"},"flight_number":"QZ7250",
		"departure":{"airport":"CGK","city":"Jakarta","datetime":"2025-12-15T15:15:00+07:00"},
		"arrival":{"airport":"DPS","city":"Denpasar","datetime":"2025-12-15T20:35:00+08:00"},
		"duration":{"total_minutes":260,"formatted":"4h 20m"},"stops":1,"price":{"amount":485000,"currency":"IDR"},
		"available_seats":88,"cabin_class":"economy","aircraft":null,"amenities":[],
		"baggage":{"carry_on":"Cabin baggage only","checked":"Additional fee"}}`
	body := strings.Replace(oneWay, `}`, `,"sortBy":"price_asc"}`, 1)
	res := decode[struct{ Flights []map[string]any }](t, call(t, newServer(provider.NewMocks(1)), searchPath, body, 200))
	assertContains(t, "flight", decode[map[string]any](t, []byte(expected)), res.Flights[0])
	if ts := res.Flights[0]["departure"].(map[string]any)["timestamp"]; ts != float64(1765786500) {
		t.Errorf("departure timestamp = %v", ts)
	}
}

func assertContains(t *testing.T, path string, want, got map[string]any) {
	t.Helper()
	for k, w := range want {
		g, ok := got[k]
		if !ok {
			t.Errorf("%s.%s is missing", path, k)
			continue
		}
		if nested, isMap := w.(map[string]any); isMap {
			assertContains(t, path+"."+k, nested, g.(map[string]any))
			continue
		}
		wj, _ := json.Marshal(w)
		gj, _ := json.Marshal(g)
		if !bytes.Equal(wj, gj) {
			t.Errorf("%s.%s = %s, want %s", path, k, gj, wj)
		}
	}
}

// Every example in Swagger UI must be a valid request that works.
func TestDocumentedExamplesWork(t *testing.T) {
	spec, err := loadSpec()
	if err != nil {
		t.Fatal(err)
	}
	h := newServer(provider.NewMocks(1))
	for _, path := range []string{searchPath, multiPath} {
		content := spec.Paths[path]["post"].RequestBody.Content["application/json"]
		if len(content.Examples) == 0 {
			t.Errorf("%s has no examples", path)
		}
		for name, ex := range content.Examples {
			t.Run(name, func(t *testing.T) {
				for _, problem := range spec.check(&content.Schema, ex.Value) {
					t.Error(problem)
				}
				call(t, h, path, string(ex.Value), 200)
			})
		}
	}
}

func TestRoundTripAndMultiCity(t *testing.T) {
	h := newServer(provider.NewMocks(1))
	round := decode[searchResponse](t, call(t, h, searchPath, strings.Replace(oneWay, "null", `"2025-12-20"`, 1), 200))
	if round.ReturnTrip == nil {
		t.Fatal("return_trip is missing")
	}
	c := round.ReturnTrip.SearchCriteria
	if c.Origin != "DPS" || c.Destination != "CGK" || c.DepartureDate != "2025-12-20" || len(round.Flights) != 13 {
		t.Errorf("return leg = %+v", c)
	}
	multi := decode[multiCityResponse](t, call(t, h, multiPath, `{"segments":[
		{"origin":"CGK","destination":"DPS","departureDate":"2025-12-15"},
		{"origin":"DPS","destination":"SUB","departureDate":"2025-12-18"}]}`, 200))
	if len(multi.Legs) != 2 || len(multi.Legs[0].Flights) != 13 || len(multi.Legs[1].Flights) != 0 {
		t.Errorf("unexpected legs: %d", len(multi.Legs))
	}
}

func TestProviderFailures(t *testing.T) {
	res := decode[searchResponse](t, call(t, newServer(provider.NewMocks(0)), searchPath, oneWay, 200))
	if len(res.Flights) != 9 || res.Metadata.ProvidersFailed != 1 || len(res.Metadata.ProviderErrors) != 1 {
		t.Errorf("metadata = %+v", res.Metadata)
	}
	onlyAirAsia := newServer(provider.NewMocks(0)[3:])
	call(t, onlyAirAsia, searchPath, oneWay, 502)
}

func TestInvalidRequests(t *testing.T) {
	h := newServer(provider.NewMocks(1))
	with := func(extra string) string { return strings.Replace(oneWay, `}`, `,`+extra+`}`, 1) }
	tests := []struct{ name, path, body, field string }{
		{"malformed", searchPath, `{`, ""},
		{"trailing data", searchPath, oneWay + `{}`, ""},
		{"misspelled filter", searchPath, with(`"filters":{"maxprize":1}`), ""},
		{"missing origin", searchPath, `{"destination":"DPS","departureDate":"2025-12-15"}`, "origin"},
		{"unknown airport", searchPath, strings.Replace(oneWay, "CGK", "ZZZ", 1), "origin"},
		{"same airport", searchPath, strings.Replace(oneWay, "CGK", "DPS", 1), "destination"},
		{"impossible date", searchPath, strings.Replace(oneWay, "12-15", "02-30", 1), "departureDate"},
		{"return before departure", searchPath, strings.Replace(oneWay, "null", `"2025-12-01"`, 1), "returnDate"},
		{"no passengers", searchPath, strings.Replace(oneWay, `:1,`, `:0,`, 1), "passengers"},
		{"unknown cabin", searchPath, strings.Replace(oneWay, "economy", "roof", 1), "cabinClass"},
		{"unknown sort", searchPath, with(`"sortBy":"random"`), "sortBy"},
		{"inverted price range", searchPath, with(`"filters":{"minPrice":2,"maxPrice":1}`), "filters.minPrice"},
		{"bad clock time", searchPath, with(`"filters":{"departureTime":{"from":"25:00"}}`), "filters.departureTime.from"},
		{"one segment", multiPath, `{"segments":[]}`, "segments"},
		{"segments out of order", multiPath, `{"segments":[{"origin":"CGK","destination":"DPS","departureDate":"2025-12-15"},{"origin":"DPS","destination":"SUB","departureDate":"2025-12-14"}]}`, "segments[1].departureDate"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := decode[errorResponse](t, call(t, h, tt.path, tt.body, 400))
			if tt.field == "" {
				return
			}
			if len(res.Error.Details) != 1 || res.Error.Details[0].Field != tt.field {
				t.Errorf("details = %+v, want one for %s", res.Error.Details, tt.field)
			}
		})
	}
	call(t, h, searchPath, `{"origin":"`+strings.Repeat("x", maxBodyBytes)+`"}`, 413)
}

func TestRouteErrorsAreJSON(t *testing.T) {
	h := newServer(nil)
	spec, err := loadSpec()
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		method, path string
		status       int
		code, allow  string
	}{
		{"GET", "/nope", 404, "not_found", ""},
		{"POST", "/api/v1/flights", 404, "not_found", ""},
		{"GET", searchPath, 405, "method_not_allowed", "POST"},
		{"POST", "/api/v1/airports", 405, "method_not_allowed", "GET, HEAD"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.path, nil))
		if rec.Code != tt.status || rec.Header().Get("Allow") != tt.allow || rec.Header().Get("Content-Type") != "application/json" {
			t.Errorf("%s %s: status %d, headers %v", tt.method, tt.path, rec.Code, rec.Header())
		}
		for _, problem := range spec.check(spec.Components.Schemas["ErrorResponse"], rec.Body.Bytes()) {
			t.Errorf("%s %s: %s", tt.method, tt.path, problem)
		}
		if got := decode[errorResponse](t, rec.Body.Bytes()).Error.Code; got != tt.code {
			t.Errorf("%s %s: code %q, want %q", tt.method, tt.path, got, tt.code)
		}
	}
	// Redirects must survive the wrapper.
	for path, want := range map[string]string{"/": "/docs/", "/docs": "/docs/"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code/100 != 3 || rec.Header().Get("Location") != want {
			t.Errorf("%s: status %d, location %q", path, rec.Code, rec.Header().Get("Location"))
		}
	}
}

func TestDocsAreServed(t *testing.T) {
	h := newServer(nil)
	for path, want := range map[string]string{
		"/openapi.json": `"openapi": "3.0.3"`, "/docs/": "SwaggerUIBundle(", "/docs/swagger-ui-bundle.js": "SwaggerUI", "/healthz": `"ok"`,
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s: status %d", path, rec.Code)
		}
	}
}

func TestFormatIDR(t *testing.T) {
	for in, want := range map[int64]string{0: "Rp 0", 999: "Rp 999", 1000: "Rp 1.000", 1250000: "Rp 1.250.000"} {
		if got := formatIDR(in); got != want {
			t.Errorf("formatIDR(%d) = %q, want %q", in, got, want)
		}
	}
}
