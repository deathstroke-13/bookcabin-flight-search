// Package httpapi exposes the search service over HTTP, together with its
// OpenAPI description and Swagger UI.
package httpapi

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"bookcabin-flight-search/internal/search"
)

const maxBodyBytes = 64 << 10

//go:embed openapi.json
var openAPISpec []byte

//go:embed swaggerui
var swaggerUI embed.FS

type Searcher interface {
	SearchLegs(ctx context.Context, legs []search.Criteria) ([]search.Result, error)
}

type handler struct {
	searcher Searcher
	log      *slog.Logger
}

func NewHandler(s Searcher, log *slog.Logger) http.Handler {
	h := handler{s, log}
	ui, err := fs.Sub(swaggerUI, "swaggerui")
	if err != nil {
		panic(err) // embedded at build time
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/flights/search", h.search)
	mux.HandleFunc("POST /api/v1/flights/search/multi-city", h.searchMultiCity)
	mux.HandleFunc("GET /api/v1/airports", h.airports)
	mux.HandleFunc("GET /api/v1/search-options", h.searchOptions)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		h.writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /openapi.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(openAPISpec)
	})
	mux.Handle("GET /docs/", http.StripPrefix("/docs/", http.FileServerFS(ui)))
	mux.Handle("GET /{$}", http.RedirectHandler("/docs/", http.StatusFound))
	return h.logRequests(h.recoverPanics(h.jsonRouteErrors(mux)))
}

func (h handler) search(w http.ResponseWriter, r *http.Request) {
	var req searchRequest
	if !h.decode(w, r, &req) {
		return
	}
	results, ok := h.run(w, r, req.legs)
	if !ok {
		return
	}
	resp := searchResponse{legResponse: newLeg(results[0])}
	if len(results) > 1 {
		back := newLeg(results[1])
		resp.ReturnTrip = &back
	}
	h.writeJSON(w, http.StatusOK, resp)
}

func (h handler) searchMultiCity(w http.ResponseWriter, r *http.Request) {
	var req multiCityRequest
	if !h.decode(w, r, &req) {
		return
	}
	results, ok := h.run(w, r, req.legs)
	if !ok {
		return
	}
	resp := multiCityResponse{Legs: make([]legResponse, len(results))}
	for i, res := range results {
		resp.Legs[i] = newLeg(res)
	}
	h.writeJSON(w, http.StatusOK, resp)
}

// run validates and executes a search. When ok is false the error response
// has already been written.
func (h handler) run(w http.ResponseWriter, r *http.Request, parse func() ([]search.Criteria, problems)) (results []search.Result, ok bool) {
	legs, invalid := parse()
	if len(invalid) > 0 {
		h.writeError(w, http.StatusBadRequest, "validation_failed", "The request is not valid", invalid...)
		return nil, false
	}
	results, err := h.searcher.SearchLegs(r.Context(), legs)
	switch {
	case err == nil:
		return results, true
	case errors.Is(err, search.ErrAllProvidersFailed):
		h.writeError(w, http.StatusBadGateway, "providers_unavailable", "No flight provider could be reached, please try again")
	case r.Context().Err() != nil: // the client has gone, nobody is listening
	default:
		h.log.Error("search failed", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal_error", "Something went wrong")
	}
	return nil, false
}

func (h handler) decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields() // a misspelled filter must not be ignored silently
	err := dec.Decode(dst)
	if err == nil && dec.Decode(&struct{}{}) != io.EOF {
		err = errors.New("unexpected data after the JSON body")
	}
	if err == nil {
		return true
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		h.writeError(w, http.StatusRequestEntityTooLarge, "body_too_large", "The request body is too large")
		return false
	}
	h.writeError(w, http.StatusBadRequest, "invalid_json", "The body could not be read: "+err.Error())
	return false
}

type errorResponse struct {
	Error errorBody `json:"error"`
}

type errorBody struct {
	Code    string       `json:"code"`
	Message string       `json:"message"`
	Details []fieldError `json:"details,omitempty"`
}

type fieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

func (h handler) writeError(w http.ResponseWriter, status int, code, message string, details ...fieldError) {
	h.writeJSON(w, status, errorResponse{errorBody{code, message, details}})
}

func (h handler) writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		h.log.Warn("write response", "error", err)
	}
}

func (h handler) recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				h.log.Error("panic", "value", v, "stack", string(debug.Stack()))
				h.writeError(w, http.StatusInternalServerError, "internal_error", "Something went wrong")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// jsonRouteErrors replaces the plain-text 404 and 405 replies of ServeMux, so
// that every API error has the same shape.
func (h handler) jsonRouteErrors(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := mux.Handler(r); pattern != "" {
			mux.ServeHTTP(w, r)
			return
		}
		// No route matched. Let the mux decide why, but keep only the outcome.
		probe := &routeProbe{header: http.Header{}}
		mux.ServeHTTP(probe, r)
		switch probe.status {
		case http.StatusNotFound:
			h.writeError(w, http.StatusNotFound, "not_found", "There is no endpoint at this path")
		case http.StatusMethodNotAllowed:
			allow := probe.header.Get("Allow")
			w.Header().Set("Allow", allow)
			h.writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "This endpoint only accepts "+allow)
		default:
			mux.ServeHTTP(w, r)
		}
	})
}

// routeProbe is a ResponseWriter that discards the body.
type routeProbe struct {
	header http.Header
	status int
}

func (p *routeProbe) Header() http.Header         { return p.header }
func (p *routeProbe) Write(b []byte) (int, error) { return len(b), nil }
func (p *routeProbe) WriteHeader(code int)        { p.status = code }

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (h handler) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{w, http.StatusOK}
		next.ServeHTTP(rec, r)
		h.log.Info("request", "method", r.Method, "path", r.URL.Path, "status", rec.status, "ms", time.Since(start).Milliseconds())
	})
}
