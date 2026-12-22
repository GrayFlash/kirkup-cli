package otlp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/GrayFlash/kirkup-cli/models"
)

const logsBody = `{
  "resourceLogs": [{
    "resource": {"attributes": [
      {"key": "service.name", "value": {"stringValue": "claude-code"}},
      {"key": "host.name", "value": {"stringValue": "autonomous-vm-1"}}
    ]},
    "scopeLogs": [{
      "logRecords": [
        {
          "timeUnixNano": "1765766400000000000",
          "body": {"stringValue": "refactor the collector"},
          "attributes": [
            {"key": "gen_ai.conversation.id", "value": {"stringValue": "conv-abc"}},
            {"key": "gen_ai.operation.name", "value": {"stringValue": "invoke_agent"}},
            {"key": "cwd", "value": {"stringValue": "/home/dev/kirkup"}},
            {"key": "git.branch", "value": {"stringValue": "main"}}
          ]
        },
        {
          "timeUnixNano": "1765766460000000000",
          "body": {"stringValue": "ran grep"},
          "attributes": [
            {"key": "gen_ai.conversation.id", "value": {"stringValue": "conv-abc"}},
            {"key": "gen_ai.operation.name", "value": {"stringValue": "execute_tool"}}
          ]
        },
        {
          "timeUnixNano": "1765766520000000000",
          "body": {"stringValue": "   "},
          "attributes": []
        }
      ]
    }]
  }]
}`

func TestParseLogs(t *testing.T) {
	events, err := ParseLogs([]byte(logsBody))
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("got %d events, want 2 (blank body must be dropped)", len(events))
	}

	first := events[0]
	if first.Prompt != "refactor the collector" {
		t.Errorf("prompt = %q", first.Prompt)
	}
	if first.Agent != "claude-code" {
		t.Errorf("agent = %q, want claude-code", first.Agent)
	}
	if first.Machine != "autonomous-vm-1" {
		t.Errorf("machine = %q, want autonomous-vm-1", first.Machine)
	}
	if first.Actor != models.ActorHuman {
		t.Errorf("actor = %q, want %q", first.Actor, models.ActorHuman)
	}
	if first.SessionID != "conv-abc" {
		t.Errorf("session = %q", first.SessionID)
	}
	if first.WorkingDir != "/home/dev/kirkup" {
		t.Errorf("working dir = %q", first.WorkingDir)
	}
	if first.GitBranch != "main" {
		t.Errorf("branch = %q", first.GitBranch)
	}
	if first.Timestamp.IsZero() {
		t.Error("timestamp is zero")
	}

	// execute_tool is agent-initiated: this is the distinction a retro needs
	// to keep autonomous volume from swamping human intent.
	if events[1].Actor != models.ActorAgent {
		t.Errorf("tool execution actor = %q, want %q", events[1].Actor, models.ActorAgent)
	}
}

const tracesBody = `{
  "resourceSpans": [{
    "resource": {"attributes": [
      {"key": "service.name", "value": {"stringValue": "codex"}}
    ]},
    "scopeSpans": [{
      "spans": [{
        "name": "invoke_agent",
        "traceId": "4bf92f3577b34da6a3ce929d0e0e4736",
        "startTimeUnixNano": "1765766400000000000",
        "attributes": [
          {"key": "gen_ai.prompt", "value": {"stringValue": "add retries"}},
          {"key": "gen_ai.operation.name", "value": {"stringValue": "invoke_agent"}}
        ]
      }]
    }]
  }]
}`

func TestParseTracesFallsBackToTraceID(t *testing.T) {
	events, err := ParseTraces([]byte(tracesBody))
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1", len(events))
	}
	if events[0].Prompt != "add retries" {
		t.Errorf("prompt = %q", events[0].Prompt)
	}
	if events[0].SessionID != "4bf92f3577b34da6a3ce929d0e0e4736" {
		t.Errorf("session = %q, want the trace id", events[0].SessionID)
	}
	if events[0].Agent != "codex" {
		t.Errorf("agent = %q", events[0].Agent)
	}
}

func TestParseRobustness(t *testing.T) {
	cases := map[string]string{
		"empty object":   `{}`,
		"empty list":     `{"resourceLogs":[]}`,
		"null resource":  `{"resourceLogs":[{"resource":null,"scopeLogs":null}]}`,
		"missing time":   `{"resourceLogs":[{"scopeLogs":[{"logRecords":[{"body":{"stringValue":"x"}}]}]}]}`,
		"no prompt text": `{"resourceLogs":[{"scopeLogs":[{"logRecords":[{"timeUnixNano":"1765766400000000000"}]}]}]}`,
		"bad nano":       `{"resourceLogs":[{"scopeLogs":[{"logRecords":[{"timeUnixNano":"abc","body":{"stringValue":"x"}}]}]}]}`,
		"negative nano":  `{"resourceLogs":[{"scopeLogs":[{"logRecords":[{"timeUnixNano":"-5","body":{"stringValue":"x"}}]}]}]}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			events, err := ParseLogs([]byte(body))
			if err != nil {
				t.Errorf("unexpected error: %v", err)
			}
			if len(events) != 0 {
				t.Errorf("got %d events, want 0", len(events))
			}
		})
	}

	if _, err := ParseLogs([]byte(`not json`)); err == nil {
		t.Error("malformed JSON should error")
	}
}

type fakeSink struct {
	events []models.PromptEvent
	err    error
}

func (f *fakeSink) Ingest(_ context.Context, e []models.PromptEvent) error {
	if f.err != nil {
		return f.err
	}
	f.events = append(f.events, e...)
	return nil
}

func TestServerAcceptsLogs(t *testing.T) {
	sink := &fakeSink{}
	srv := NewServer("127.0.0.1:0", sink, discardLogger())

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/logs", bytes.NewReader([]byte(logsBody)))
	req.Header.Set("Content-Type", "application/json")
	srv.srv.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if len(sink.events) != 2 {
		t.Errorf("sink got %d events, want 2", len(sink.events))
	}
	var out struct{}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Errorf("response is not the empty OTLP success body: %v", err)
	}
}

func TestServerRejectsProtobuf(t *testing.T) {
	srv := NewServer("127.0.0.1:0", &fakeSink{}, discardLogger())

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/logs", bytes.NewReader([]byte{0x0a, 0x01}))
	req.Header.Set("Content-Type", "application/x-protobuf")
	srv.srv.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("status = %d, want 415", rec.Code)
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte("http/json")) {
		t.Errorf("error should name the fix, got %q", rec.Body.String())
	}
}

func TestServerAcceptsMetricsWithoutStoring(t *testing.T) {
	sink := &fakeSink{}
	srv := NewServer("127.0.0.1:0", sink, discardLogger())

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/metrics", bytes.NewReader([]byte(`{"resourceMetrics":[]}`)))
	req.Header.Set("Content-Type", "application/json")
	srv.srv.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rec.Code)
	}
	if len(sink.events) != 0 {
		t.Errorf("metrics must not produce events, got %d", len(sink.events))
	}
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// A pushed batch is gone if dropped, so a store failure must surface as a 5xx
// for the exporter to retry rather than a 200 that silently loses the data.
func TestServerRefusesDeliveryWhenStoreFails(t *testing.T) {
	sink := &fakeSink{err: errors.New("no such table: prompt_events")}
	srv := NewServer("127.0.0.1:0", sink, discardLogger())

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/logs", bytes.NewReader([]byte(logsBody)))
	req.Header.Set("Content-Type", "application/json")
	srv.srv.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500 so the exporter retries", rec.Code)
	}
}
