// Package web serves the live view: a page, a stream of market snapshots and one
// endpoint for requests.
package web

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/live"
)

//go:embed static
var static embed.FS

const (
	frame       = 100 * time.Millisecond
	defaultBar  = 30
	defaultBars = 90
)

// Server shares one market between any number of browser windows.
type Server struct {
	mu     sync.Mutex
	market *live.Market
}

// NewServer returns a server for a market. The market must not be used by
// anyone else afterwards.
func NewServer(m *live.Market) *Server { return &Server{market: m} }

// Run moves the market forward in real time until ctx ends, then closes it.
func (s *Server) Run(ctx context.Context) error {
	tick := time.NewTicker(frame / 2)
	defer tick.Stop()
	last := time.Now()
	for {
		select {
		case <-ctx.Done():
			s.mu.Lock()
			defer s.mu.Unlock()
			return s.market.Close()
		case now := <-tick.C:
			s.mu.Lock()
			s.market.Advance(now.Sub(last).Seconds())
			s.mu.Unlock()
			last = now
		}
	}
}

// Handler returns the HTTP routes. Requests that change something are refused
// when they come from another website.
func (s *Server) Handler() http.Handler {
	files, err := fs.Sub(static, "static")
	if err != nil {
		panic(err) // the folder is compiled in, so this cannot happen
	}
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(files))
	mux.HandleFunc("GET /api/state", s.state)
	mux.HandleFunc("GET /api/stream", s.stream)
	mux.HandleFunc("POST /api/do", s.do)
	return http.NewCrossOriginProtection().Handler(mux)
}

func (s *Server) snapshot(r *http.Request) ([]byte, error) {
	number := func(name string, fallback int) (int, error) {
		text := r.URL.Query().Get(name)
		if text == "" {
			return fallback, nil
		}
		n, err := strconv.Atoi(text)
		if err != nil || n < 1 {
			return 0, fmt.Errorf("%s must be a positive whole number", name)
		}
		return n, nil
	}
	bar, err1 := number("bar", defaultBar)
	count, err2 := number("count", defaultBars)
	if err := errors.Join(err1, err2); err != nil {
		return nil, err
	}
	s.mu.Lock()
	snap := s.market.Snapshot(int64(bar), count)
	s.mu.Unlock()
	return json.Marshal(snap)
}

func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	b, err := s.snapshot(r)
	if err != nil {
		reply(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(b)
}

// stream sends snapshots as server-sent events.
func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	b, err := s.snapshot(r)
	if err != nil {
		reply(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	out := http.NewResponseController(w)
	tick := time.NewTicker(frame)
	defer tick.Stop()
	for {
		if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
			return
		}
		if err := out.Flush(); err != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
		}
		if b, err = s.snapshot(r); err != nil {
			return
		}
	}
}

func (s *Server) do(w http.ResponseWriter, r *http.Request) {
	var req live.Request
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if err := d.Decode(&req); err != nil {
		reply(w, http.StatusBadRequest, fmt.Errorf("cannot read the request: %w", err))
		return
	}
	s.mu.Lock()
	err := s.market.Do(req)
	s.mu.Unlock()
	if err != nil {
		reply(w, http.StatusUnprocessableEntity, err)
		return
	}
	reply(w, http.StatusOK, nil)
}

func reply(w http.ResponseWriter, status int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	body := map[string]string{}
	if err != nil {
		body["error"] = err.Error()
	}
	json.NewEncoder(w).Encode(body)
}
