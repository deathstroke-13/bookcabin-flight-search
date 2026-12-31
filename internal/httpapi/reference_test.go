package httpapi

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"bookcabin-flight-search/internal/provider"
)

func TestAirports(t *testing.T) {
	h := newServer(provider.NewMocks(1))
	list := decode[airportsResponse](t, request(t, h, http.MethodGet, "/api/v1/airports", "", 200)).Airports
	if len(list) != 20 {
		t.Errorf("%d airports, want 20", len(list))
	}
	if !slices.IsSortedFunc(list, func(a, b airportResponse) int {
		return strings.Compare(a.City+a.Code, b.City+b.Code)
	}) {
		t.Error("airports are not sorted by city")
	}
	for _, want := range []airportResponse{
		{"CGK", "Jakarta", "WIB", "+07:00"}, {"DPS", "Denpasar", "WITA", "+08:00"}, {"DJJ", "Jayapura", "WIT", "+09:00"},
	} {
		if !slices.Contains(list, want) {
			t.Errorf("missing %+v", want)
		}
	}
}

// TestSearchOptionsAreAccepted sends every advertised value back to the search
// endpoint, so the list cannot offer something the API rejects.
func TestSearchOptionsAreAccepted(t *testing.T) {
	h := newServer(provider.NewMocks(1))
	opts := decode[searchOptionsResponse](t, request(t, h, http.MethodGet, "/api/v1/search-options", "", 200))
	with := func(extra string) string { return strings.Replace(oneWay, `}`, `,`+extra+`}`, 1) }

	for _, s := range opts.SortOrders {
		call(t, h, searchPath, with(fmt.Sprintf(`"sortBy":%q`, s)), 200)
	}
	for _, c := range opts.CabinClasses {
		call(t, h, searchPath, strings.Replace(oneWay, "economy", string(c), 1), 200)
	}
	total := 0
	for _, a := range opts.Airlines {
		res := decode[searchResponse](t, call(t, h, searchPath, with(fmt.Sprintf(`"filters":{"airlines":[%q]}`, a.Code)), 200))
		total += len(res.Flights)
		for _, f := range res.Flights {
			if f.Airline != a {
				t.Errorf("advertised %+v, flights have %+v", a, f.Airline)
			}
		}
	}
	if total != 13 {
		t.Errorf("the advertised airlines cover %d flights, want all 13", total)
	}
}
