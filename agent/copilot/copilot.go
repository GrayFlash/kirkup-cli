// Package copilot reads prompt events from GitHub Copilot CLI session logs.
//
// Copilot gives each session a directory under ~/.copilot/session-state/ and
// writes the transcript to events.jsonl inside it. Every line shares the
// envelope {type, data, id, parentId, timestamp}; user prompts arrive as
// type="user.message" with the text as typed under data.content.
//
// Unlike the other agents, Copilot does not record a working directory on the
// events themselves. It lives in the session.start event's context and in a
// sibling workspace.yaml, so both are consulted.
//
// ~/.copilot/history-session-state/ is the pre-rename location and is still
// globbed so existing history is not dropped.
package copilot

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/GrayFlash/kirkup-cli/models"
)

type Adapter struct{}

func New() *Adapter { return &Adapter{} }

func (a *Adapter) Name() string { return "copilot-cli" }

func (a *Adapter) Detect() bool {
	base, ok := copilotBase()
	if !ok {
		return false
	}
	for _, dir := range []string{"session-state", "history-session-state"} {
		if _, err := os.Stat(filepath.Join(base, dir)); err == nil {
			return true
		}
	}
	return false
}

func (a *Adapter) WatchGlobs() []string {
	base, ok := copilotBase()
	if !ok {
		return nil
	}
	return []string{
		filepath.Join(base, "session-state", "*", "events.jsonl"),
		filepath.Join(base, "history-session-state", "*", "events.jsonl"),
	}
}

type envelope struct {
	Type      string          `json:"type"`
	Timestamp string          `json:"timestamp"`
	Data      json.RawMessage `json:"data"`
}

type userMessage struct {
	Content string `json:"content"`
}

type sessionStart struct {
	SessionID string `json:"sessionId"`
	Context   struct {
		CWD     string `json:"cwd"`
		GitRoot string `json:"git_root"`
		Branch  string `json:"branch"`
	} `json:"context"`
}

// workspaceFile mirrors the sibling workspace.yaml written alongside events.jsonl.
type workspaceFile struct {
	CWD     string `yaml:"cwd"`
	GitRoot string `yaml:"git_root"`
	Branch  string `yaml:"branch"`
}

func (a *Adapter) Events(_ context.Context, path string) ([]models.PromptEvent, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	// The session directory name is the session id when session.start is absent.
	sessionID := filepath.Base(filepath.Dir(path))
	ws := readWorkspace(filepath.Dir(path))
	cwd, branch := ws.CWD, ws.Branch

	var events []models.PromptEvent
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}

		var env envelope
		if err := json.Unmarshal(line, &env); err != nil {
			continue
		}

		switch env.Type {
		case "session.start":
			var start sessionStart
			if err := json.Unmarshal(env.Data, &start); err != nil {
				continue
			}
			if start.SessionID != "" {
				sessionID = start.SessionID
			}
			// workspace.yaml is authoritative when present; session.start fills
			// in for sessions written before it existed.
			if cwd == "" {
				cwd = firstNonEmpty(start.Context.CWD, start.Context.GitRoot)
			}
			if branch == "" {
				branch = start.Context.Branch
			}

		case "user.message":
			var msg userMessage
			if err := json.Unmarshal(env.Data, &msg); err != nil {
				continue
			}
			prompt := strings.TrimSpace(msg.Content)
			if prompt == "" {
				continue
			}
			ts, err := time.Parse(time.RFC3339, env.Timestamp)
			if err != nil {
				continue
			}
			events = append(events, models.PromptEvent{
				Timestamp:  ts,
				Agent:      a.Name(),
				Actor:      models.ActorHuman,
				SessionID:  sessionID,
				Prompt:     prompt,
				WorkingDir: cwd,
				GitBranch:  branch,
			})
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, err
	}

	for i := range events {
		if events[i].WorkingDir == "" {
			events[i].WorkingDir = cwd
		}
		if events[i].GitBranch == "" {
			events[i].GitBranch = branch
		}
		if events[i].SessionID == "" {
			events[i].SessionID = sessionID
		}
	}

	return events, nil
}

// readWorkspace loads the sibling workspace.yaml, returning a zero value when it
// is missing or unreadable — it is supplementary, never required.
func readWorkspace(dir string) workspaceFile {
	var ws workspaceFile
	data, err := os.ReadFile(filepath.Join(dir, "workspace.yaml"))
	if err != nil {
		return ws
	}
	_ = yaml.Unmarshal(data, &ws)
	return ws
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func copilotBase() (string, bool) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", false
	}
	return filepath.Join(home, ".copilot"), true
}
