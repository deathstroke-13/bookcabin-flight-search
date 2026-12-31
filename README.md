# Flight Search & Aggregation

A Go service that searches Garuda Indonesia, Lion Air, Batik Air and AirAsia in parallel, normalizes
their responses into one format, and returns a filtered and ranked list.

## Run

Needs Go 1.22 or newer. There are no third-party Go modules, so nothing is downloaded.

```sh
go run ./cmd/server
```

Open **http://localhost:8080/docs/** for Swagger UI. Pick an example and press *Execute*. The raw
OpenAPI 3.0 document is at `/openapi.json`.

```sh
curl -s localhost:8080/api/v1/flights/search -d '{
  "origin": "CGK", "destination": "DPS", "departureDate": "2025-12-15",
  "returnDate": null, "passengers": 1, "cabinClass": "economy",
  "filters": {"maxStops": 0, "departureTime": {"from": "05:00", "to": "12:00"}},
  "sortBy": "price_asc"
}'
```

Or with Docker, without installing Go:

```sh
docker build -t flight-search .
docker run --rm -p 8080:8080 flight-search
```

If port 8080 is taken, use `-p 8081:8080` and open port 8081 instead. Pass settings with `-e`, for example
`-e AIRASIA_SUCCESS_RATE=0`.

Tests: `go test -race ./...` (the race detector needs a C compiler; without one, leave out `-race`)

| Endpoint | Purpose |
|---|---|
| `POST /api/v1/flights/search` | One way, or round trip when `returnDate` is set |
| `POST /api/v1/flights/search/multi-city` | Two to six segments |
| `GET /api/v1/airports` | Supported airports, with city and time zone |
| `GET /api/v1/search-options` | Airlines, cabin classes, sort orders, defaults and limits for a search form |
| `GET /healthz` | Liveness |

**Mock data limits.** The supplied files only contain CGK to DPS on 2025-12-15. Any other route or date
returns an empty list, including the return leg of a round trip. Past dates are accepted for the same reason.

## How it works

```
httpapi      validate the request, shape the response, OpenAPI and Swagger UI
  search     cache -> score -> filter -> sort
    aggregator   parallel fan-out, failure isolation, price comparison
      provider   retry( rate limit( attempt timeout( transport + parser )))
flight, airport  domain model, city and time zone reference data
```

Each layer depends only on the ones below it. A provider is a *transport* (how the bytes arrive) and a
*parser* (how that airline's payload maps to the common model). Only the transport is mocked.

## Design choices

- **One provider cannot break a search.** Errors, timeouts and panics are caught per provider and listed
  in `metadata.provider_errors`. The API returns 502 only when every provider fails.
- **Every API error has the same JSON shape**, including 404 and 405 for unknown paths and wrong methods.
- **One bad record cannot break a provider.** Records are decoded one by one. Invalid ones are logged,
  dropped and counted in `metadata.rejected_flights`.
- **Retries** apply only to transient failures, use exponential backoff with jitter, and each one consumes
  a rate-limit token. With AirAsia at 90% success and three attempts, about 1 search in 1,000 lacks it.
- **Cache** is an in-memory LRU with a TTL. Its key is the route, date, passengers and cabin, so changing
  filters or sorting never refetches. Partial results are kept for 5 seconds instead of 60. Simultaneous
  identical searches share one fetch. With several instances this should move to Redis.
- **Price comparison** groups offers by flight number and departure time. The cheapest one with enough
  seats is shown, and the others appear in `other_offers`. No flight in the mock data is sold by two
  providers, so this is only visible in the tests.
- **Best value** (default order) is
  `100 * (0.5 * cheapest/price + 0.3 * shortest/duration + 0.2 / (1 + stops))`.
  Ratios are used because min-max scaling lets a single expensive outlier hide the differences between the
  rest. Scores are computed before filtering, so they do not move when a filter changes. The weights are a
  judgement call and live in `internal/search/rank.go`.
- **Time zones.** Every time is converted to its airport's zone (WIB, WITA or WIT). Durations come from the
  two instants, never from local clock times.
- **Complexity.** Merging and sorting are O(n log n) and filtering is O(n). Response time is set by the
  slowest provider (Batik Air, 200-400 ms), or a few milliseconds from the cache.
- **OpenAPI stays correct** because the tests check real responses, and every documented example, against
  `openapi.json`.

## Problems found in the supplied data

| Where | Problem | Handling |
|---|---|---|
| Garuda `GA315` | Top level says CGK to SUB with 0 stops, but the segments continue to DPS | Itinerary rebuilt from the segments |
| Garuda `GA315` | Second segment says 90 minutes, its timestamps say 30 | Timestamps used, with a warning |
| Batik `ID7042` | `travelTime` is 3h 5m, the timestamps say 4h 5m | Timestamps used, with a warning |
| `expected_result.json` | Both `timestamp` values are in December 2024, and do not match the `datetime` next to them | Correct Unix time returned (1765786500 for the departure) |
| `expected_result.json` | `total_results` is 15, but the four files hold 13 flights | 13 returned |

Warnings appear in the flight's `data_warnings`.

## Assumptions

- The price is returned as the provider quotes it and is not multiplied by passengers.
- Garuda's baggage numbers (`"checked": 2`) are pieces.
- Round-trip and multi-city legs are searched independently, and filters apply to every leg.
- Fields not in `expected_result.json` (such as `best_value_score`, `layovers` and `price.formatted`) are
  additions. Nothing in the expected format was renamed or removed.

## Configuration

| Variable | Default | |
|---|---|---|
| `PORT` | `8080` | |
| `AIRASIA_SUCCESS_RATE` | `0.9` | Set to `0` to see a partial result |
| `PROVIDER_TIMEOUT` | `2s` | Total per provider, including retries |
| `PROVIDER_ATTEMPT_TIMEOUT` | `600ms` | |
| `PROVIDER_MAX_ATTEMPTS` | `3` | |
| `PROVIDER_RATE_PER_SECOND`, `PROVIDER_RATE_BURST` | `20`, `20` | Per provider |
| `CACHE_TTL`, `CACHE_PARTIAL_TTL` | `60s`, `5s` | `0s` disables |
| `CACHE_MAX_ENTRIES` | `1000` | |

Swagger UI (Apache 2.0) is bundled in `internal/httpapi/swaggerui`.
