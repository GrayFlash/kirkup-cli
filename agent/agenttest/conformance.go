// Package agenttest provides a shared conformance suite for agent adapters.
//
// Agent log formats change without notice, and the failure mode is quiet: an
// adapter keeps compiling, keeps being detected, and simply stops returning
// events. Running every adapter through the same fixture-backed checks turns
// that silence into a test failure.
package agenttest

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/GrayFlash/kirkup-cli/models"
)

// Adapter is the subset of agent.Adapter this suite exercises. It is declared
// here rather than imported so that adapter packages can use the suite in their
// own tests without an import cycle.
type Adapter interface {
	Name() string
	Events(ctx context.Context, path string) ([]models.PromptEvent, error)
}

// Case describes the events an adapter is expected to produce from a fixture.
type Case struct {
	// Fixture is a path to a sample log file, usually under testdata/.
	Fixture string
	// WantPrompts are the prompt strings expected, in order.
	WantPrompts []string
	// WantSessionID, when set, must match every event's session id.
	WantSessionID string
	// WantWorkingDir, when set, must match every event's working directory.
	WantWorkingDir string
}

// Run asserts that the adapter parses the fixture as described and that every
// event satisfies the invariants the collector depends on.
func Run(t *testing.T, a Adapter, c Case) {
	t.Helper()

	events, err := a.Events(context.Background(), c.Fixture)
	if err != nil {
		t.Fatalf("Events(%s) returned error: %v", c.Fixture, err)
	}

	if len(events) == 0 && len(c.WantPrompts) > 0 {
		t.Fatalf("Events(%s) returned no events from a known-good fixture — "+
			"this is what a silent log format change looks like", c.Fixture)
	}

	if got, want := len(events), len(c.WantPrompts); got != want {
		t.Errorf("event count = %d, want %d", got, want)
		for i, e := range events {
			t.Logf("  [%d] %q", i, e.Prompt)
		}
		return
	}

	for i, e := range events {
		if e.Prompt != c.WantPrompts[i] {
			t.Errorf("event %d prompt = %q, want %q", i, e.Prompt, c.WantPrompts[i])
		}
		if e.Agent != a.Name() {
			t.Errorf("event %d agent = %q, want %q", i, e.Agent, a.Name())
		}
		if e.Timestamp.IsZero() {
			t.Errorf("event %d has a zero timestamp; it cannot be placed in a retro", i)
		}
		// Log adapters read prompts as typed; an agent's own turns are filtered
		// out before this point, so anything they return is human-initiated.
		if e.Actor != models.ActorHuman {
			t.Errorf("event %d actor = %q, want %q", i, e.Actor, models.ActorHuman)
		}
		if c.WantSessionID != "" && e.SessionID != c.WantSessionID {
			t.Errorf("event %d session = %q, want %q", i, e.SessionID, c.WantSessionID)
		}
		if c.WantWorkingDir != "" && e.WorkingDir != c.WantWorkingDir {
			t.Errorf("event %d working dir = %q, want %q", i, e.WorkingDir, c.WantWorkingDir)
		}
	}
}

// RunRobustness asserts the adapter survives the inputs a real log directory
// eventually produces. The invariants are deliberately narrow so they hold for
// every adapter regardless of whether it reads JSONL, a JSON document, or a
// SQLite database:
//
//  1. No input may panic.
//  2. Garbage never yields events — a format change must not invent data.
//  3. An empty or whitespace-only file is not an error. Agents routinely create
//     a log file before writing to it, and erroring there makes the collector
//     drop the file on every poll until the agent happens to flush.
//  4. A missing file is an error.
//
// Returning an error on genuinely malformed content is allowed, and preferred
// over silently succeeding: drift should stay visible.
func RunRobustness(t *testing.T, a Adapter) {
	t.Helper()

	cases := []struct {
		name      string
		content   string
		wantNoErr bool
	}{
		{name: "empty", content: "", wantNoErr: true},
		{name: "blank lines", content: "\n\n\n", wantNoErr: true},
		{name: "whitespace only", content: "   \n\t\n", wantNoErr: true},
		{name: "truncated json", content: `{"type":"user.message","data":{"content":"half a li`},
		{name: "unrelated json", content: `{"hello":"world"}` + "\n"},
		{name: "not json at all", content: "this is not json\n"},
		{name: "null bytes", content: "\x00\x00\n"},
		{name: "empty json objects", content: "{}\n{}\n"},
	}

	dir := t.TempDir()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(dir, "events.jsonl")
			if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
				t.Fatal(err)
			}

			events, err := a.Events(context.Background(), path)
			if tc.wantNoErr && err != nil {
				t.Errorf("Events on %s input returned error: %v\n"+
					"an agent creates its log file before writing to it, so this "+
					"makes the collector drop the file until the agent flushes", tc.name, err)
			}
			if len(events) != 0 {
				t.Errorf("Events on %s input returned %d events, want 0", tc.name, len(events))
			}
		})
	}

	t.Run("missing file", func(t *testing.T) {
		if _, err := a.Events(context.Background(), filepath.Join(dir, "nope.jsonl")); err == nil {
			t.Error("Events on a missing file should return an error")
		}
	})
}
