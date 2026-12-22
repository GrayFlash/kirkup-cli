package copilot

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/GrayFlash/kirkup-cli/agent/agenttest"
)

func fixture() string {
	return filepath.Join("testdata", "9f3a1c20-session", "events.jsonl")
}

func TestEventsConformance(t *testing.T) {
	agenttest.Run(t, New(), agenttest.Case{
		Fixture: fixture(),
		WantPrompts: []string{
			"why does the health check flap?",
			"raise the timeout to 5s",
		},
		WantSessionID:  "9f3a1c20-4d7e-4b11-9c3f-2b7a51e0d9aa",
		WantWorkingDir: "/home/dev/api",
	})
}

func TestEventsRobustness(t *testing.T) {
	agenttest.RunRobustness(t, New())
}

func TestBranchComesFromWorkspace(t *testing.T) {
	events, err := New().Events(context.Background(), fixture())
	if err != nil {
		t.Fatal(err)
	}
	for i, e := range events {
		if e.GitBranch != "feat/retries" {
			t.Errorf("event %d branch = %q, want %q", i, e.GitBranch, "feat/retries")
		}
	}
}

// Copilot records no working directory on events, so a session directory with
// no workspace.yaml and no session.start must still yield usable prompts rather
// than dropping them.
func TestWorkingDirAbsentStillParses(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.jsonl")
	line := `{"type":"user.message","id":"a","timestamp":"2026-12-02T10:00:12.000Z","data":{"content":"still counts"}}` + "\n"
	if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}

	events, err := New().Events(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1", len(events))
	}
	if events[0].Prompt != "still counts" {
		t.Errorf("prompt = %q", events[0].Prompt)
	}
	if events[0].SessionID != filepath.Base(dir) {
		t.Errorf("session id = %q, want the directory name %q", events[0].SessionID, filepath.Base(dir))
	}
}
