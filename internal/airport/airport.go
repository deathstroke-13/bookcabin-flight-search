// Package airport holds the reference data (city, time zone) needed to
// interpret provider timestamps and to fill in fields some providers omit.
package airport

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // embed the tz database so minimal containers work
)

type Airport struct {
	Code     string
	City     string
	Location *time.Location
}

var (
	wib  = mustLoad("Asia/Jakarta")  // UTC+7
	wita = mustLoad("Asia/Makassar") // UTC+8
	wit  = mustLoad("Asia/Jayapura") // UTC+9
)

var airports = index(
	Airport{"CGK", "Jakarta", wib},
	Airport{"HLP", "Jakarta", wib},
	Airport{"BDO", "Bandung", wib},
	Airport{"SRG", "Semarang", wib},
	Airport{"SOC", "Solo", wib},
	Airport{"YIA", "Yogyakarta", wib},
	Airport{"SUB", "Surabaya", wib},
	Airport{"KNO", "Medan", wib},
	Airport{"PDG", "Padang", wib},
	Airport{"PLM", "Palembang", wib},
	Airport{"BTH", "Batam", wib},
	Airport{"PNK", "Pontianak", wib},
	Airport{"DPS", "Denpasar", wita},
	Airport{"LOP", "Lombok", wita},
	Airport{"UPG", "Makassar", wita},
	Airport{"BPN", "Balikpapan", wita},
	Airport{"MDC", "Manado", wita},
	Airport{"AMQ", "Ambon", wit},
	Airport{"DJJ", "Jayapura", wit},
	Airport{"SOQ", "Sorong", wit},
)

// Lookup finds an airport by IATA code, ignoring case and surrounding space.
func Lookup(code string) (Airport, bool) {
	a, ok := airports[strings.ToUpper(strings.TrimSpace(code))]
	return a, ok
}

// All returns every supported airport, ordered by city and then code.
func All() []Airport {
	list := make([]Airport, 0, len(airports))
	for _, a := range airports {
		list = append(list, a)
	}
	slices.SortFunc(list, func(a, b Airport) int {
		return cmp.Or(cmp.Compare(a.City, b.City), cmp.Compare(a.Code, b.Code))
	})
	return list
}

func index(list ...Airport) map[string]Airport {
	m := make(map[string]Airport, len(list))
	for _, a := range list {
		m[a.Code] = a
	}
	return m
}

func mustLoad(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(fmt.Sprintf("airport: load %s: %v", name, err))
	}
	return loc
}
