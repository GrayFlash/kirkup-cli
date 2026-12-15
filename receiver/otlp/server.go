package otlp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/GrayFlash/kirkup-cli/models"
)

// maxBodyBytes caps a single OTLP request. Exporters batch, so this is generous.
const maxBodyBytes = 16 << 20

// Sink receives events parsed out of OTLP requests.
type Sink interface {
	Ingest(ctx context.Context, events []models.PromptEvent) error
}

// Server accepts OTLP/HTTP JSON on /v1/logs and /v1/traces.
type Server struct {
	addr string
	sink Sink
	log  *slog.Logger
	srv  *http.Server
}

func NewServer(addr string, sink Sink, log *slog.Logger) *Server {
	s := &Server{addr: addr, sink: sink, log: log}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/logs", s.handle(ParseLogs))
	mux.HandleFunc("POST /v1/traces", s.handle(ParseTraces))
	mux.HandleFunc("POST /v1/metrics", s.handleDiscard)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	s.srv = &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	return s
}

// Addr returns the configured listen address.
func (s *Server) Addr() string { return s.addr }

func (s *Server) ListenAndServe() error {
	if err := s.srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func (s *Server) Shutdown(ctx context.Context) error {
	return s.srv.Shutdown(ctx)
}

type parseFunc func([]byte) ([]models.PromptEvent, error)

func (s *Server) handle(parse parseFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if ct := r.Header.Get("Content-Type"); ct != "" &&
			!jsonContentType(ct) {
			// Exporters default to http/protobuf; say so rather than failing opaquely.
			http.Error(w, "kirkup accepts OTLP/HTTP JSON only; "+
				"set OTEL_EXPORTER_OTLP_PROTOCOL=http/json", http.StatusUnsupportedMediaType)
			return
		}

		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
		if err != nil {
			http.Error(w, "read body", http.StatusBadRequest)
			return
		}

		events, err := parse(body)
		if err != nil {
			s.log.Debug("otlp parse error", "path", r.URL.Path, "err", err)
			http.Error(w, "malformed OTLP JSON", http.StatusBadRequest)
			return
		}

		if len(events) > 0 {
			if err := s.sink.Ingest(r.Context(), events); err != nil {
				s.log.Error("otlp ingest", "err", err)
				http.Error(w, "ingest failed", http.StatusInternalServerError)
				return
			}
			s.log.Debug("otlp ingested", "path", r.URL.Path, "events", len(events))
		}

		writeSuccess(w)
	}
}

// handleDiscard accepts metrics so an exporter sending all signals to one
// endpoint does not log errors. kirkup records prompts, not counters.
func (s *Server) handleDiscard(w http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, http.MaxBytesReader(w, r.Body, maxBodyBytes))
	writeSuccess(w)
}

// writeSuccess returns the empty OTLP success response.
func writeSuccess(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(struct{}{})
}

func jsonContentType(ct string) bool {
	for _, prefix := range []string{"application/json", "application/x-ndjson"} {
		if len(ct) >= len(prefix) && ct[:len(prefix)] == prefix {
			return true
		}
	}
	return false
}

// Endpoint renders the exporter configuration a user needs.
func (s *Server) Endpoint() string {
	return fmt.Sprintf("http://%s", s.addr)
}
