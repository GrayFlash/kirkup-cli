package codex

import (
	"path/filepath"
	"testing"

	"github.com/GrayFlash/kirkup-cli/agent/agenttest"
)

const fixtureUUID = "2ae80e84-33b2-4de1-945d-dff552e58df4"

func TestEventsConformance(t *testing.T) {
	agenttest.Run(t, New(), agenttest.Case{
		Fixture: filepath.Join("testdata",
			"rollout-2026-12-01T09-14-22-"+fixtureUUID+".jsonl"),
		WantPrompts: []string{
			"add a retry to the fetch helper",
			"now cover it with a test",
		},
		WantSessionID:  fixtureUUID,
		WantWorkingDir: "/home/dev/project",
	})
}

func TestEventsRobustness(t *testing.T) {
	agenttest.RunRobustness(t, New())
}

func TestSessionIDFromPath(t *testing.T) {
	cases := map[string]string{
		"rollout-2026-12-01T09-14-22-" + fixtureUUID + ".jsonl": fixtureUUID,
		"rollout-no-uuid-here.jsonl":                            "",
		"":                                                      "",
	}
	for in, want := range cases {
		if got := sessionIDFromPath(in); got != want {
			t.Errorf("sessionIDFromPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestExtractContentShapes(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"bare string payload", `"just text"`, "just text"},
		{"content string", `{"content":"hello"}`, "hello"},
		{"content blocks", `{"content":[{"type":"input_text","text":"a"},{"type":"input_text","text":"b"}]}`, "a\nb"},
		{"empty content", `{"content":""}`, ""},
		{"no content key", `{"other":1}`, ""},
		{"blocks without text", `{"content":[{"type":"image"}]}`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := extractContent([]byte(tc.in)); got != tc.want {
				t.Errorf("extractContent(%s) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
