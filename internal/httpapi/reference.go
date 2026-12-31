package httpapi

import (
	"net/http"
	"time"

	"bookcabin-flight-search/internal/airport"
	"bookcabin-flight-search/internal/flight"
	"bookcabin-flight-search/internal/search"
)

// Reference data for clients that build a search form. None of it depends on
// the providers, so these endpoints work even when every airline is down.

type airportsResponse struct {
	Airports []airportResponse `json:"airports"`
}

type airportResponse struct {
	Code      string `json:"code"`
	City      string `json:"city"`
	Timezone  string `json:"timezone"`   // WIB, WITA or WIT
	UTCOffset string `json:"utc_offset"` // +07:00
}

type searchOptionsResponse struct {
	Airlines          []airlineResponse `json:"airlines"`
	CabinClasses      []flight.Cabin    `json:"cabin_classes"`
	SortOrders        []search.Sort     `json:"sort_orders"`
	DefaultCabinClass flight.Cabin      `json:"default_cabin_class"`
	DefaultSortOrder  search.Sort       `json:"default_sort_order"`
	MaxPassengers     int               `json:"max_passengers"`
	MultiCitySegments rangeResponse     `json:"multi_city_segments"`
}

type rangeResponse struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

func (h handler) airports(w http.ResponseWriter, _ *http.Request) {
	now := time.Now()
	resp := airportsResponse{Airports: []airportResponse{}}
	for _, a := range airport.All() {
		local := now.In(a.Location)
		zone, _ := local.Zone()
		resp.Airports = append(resp.Airports, airportResponse{a.Code, a.City, zone, local.Format("-07:00")})
	}
	h.writeJSON(w, http.StatusOK, resp)
}

func (h handler) searchOptions(w http.ResponseWriter, _ *http.Request) {
	h.writeJSON(w, http.StatusOK, searchOptionsResponse{
		Airlines: []airlineResponse{
			{"AirAsia", "QZ"}, {"Batik Air", "ID"}, {"Garuda Indonesia", "GA"}, {"Lion Air", "JT"},
		},
		CabinClasses:      flight.Cabins(),
		SortOrders:        search.Sorts(),
		DefaultCabinClass: defaultCabin,
		DefaultSortOrder:  defaultSort,
		MaxPassengers:     maxPassengers,
		MultiCitySegments: rangeResponse{minSegments, maxSegments},
	})
}
