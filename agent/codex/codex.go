// Package codex reads prompt events from OpenAI Codex CLI rollout logs.
//
// Codex writes one JSONL rollout file per session under
// ~/.codex/sessions/YYYY/MM/DD/rollout-<timestamp>-<uuid>.jsonl. Each line is
// an envelope of {timestamp, type, payload}; user prompts arrive as
// type="input_item" with the text under payload.content.
//
// Codex compresses older rollouts to .jsonl.zst. Those are deliberately not
// globbed — decompressing them would pull in a dependency for history that is
// usually already summarised. "kirkup doctor" counts them so the gap is
// visible rather than silent.
package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/GrayFlash/kirkup-cli/models"
)

type Adapter struct{}

func New() *Adapter { return &Adapter{} }

func (a *Adapter) Name() string { return "codex-cli" }

func (a *Adapter) Detect() bool {
	base, ok := codexBase()
	if !ok {
		return false
	}
	_, err := os.Stat(filepath.Join(base, "sessions"))
	return err == nil
}

func (a *Adapter) WatchGlobs() []string {
	base, ok := codexBase()
	if !ok {
		return nil
	}
	// sessions/YYYY/MM/DD/rollout-*.jsonl — filepath.Match does not support
	// "**", so the date hierarchy is spelled out.
	return []string{filepath.Join(base, "sessions", "*", "*", "*", "*.jsonl")}
}

// envelope is the shared shape of every line in a rollout file.
type envelope struct {
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

// sessionMeta carries session identity. Codex has moved these field names
// between versions, so each is tried in turn and a missing value degrades to
// the UUID in the filename rather than failing the parse.
type sessionMeta struct {
	ID        string `json:"id"`
	SessionID string `json:"session_id"`
	CWD       string `json:"cwd"`
	Cwd       string `json:"working_directory"`
}

var rolloutUUIDRe = regexp.MustCompile(`([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})`)

func (a *Adapter) Events(_ context.Context, path string) ([]models.PromptEvent, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	sessionID := sessionIDFromPath(path)
	var cwd string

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
		case "session_meta":
			var meta sessionMeta
			if err := json.Unmarshal(env.Payload, &meta); err != nil {
				continue
			}
			if id := firstNonEmpty(meta.ID, meta.SessionID); id != "" {
				sessionID = id
			}
			cwd = firstNonEmpty(meta.CWD, meta.Cwd)

		case "input_item":
			prompt := extractContent(env.Payload)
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
			})
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, err
	}

	// session_meta is the first line, but a resumed or truncated rollout can
	// surface it late; backfill anything parsed before it was seen.
	for i := range events {
		if events[i].WorkingDir == "" {
			events[i].WorkingDir = cwd
		}
		if events[i].SessionID == "" {
			events[i].SessionID = sessionID
		}
	}

	return events, nil
}

// extractContent reads prompt text from an input_item payload, which may hold a
// bare string, {content: "..."}, or {content: [{type: "input_text", text: ...}]}.
func extractContent(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}

	var direct struct {
		Content json.RawMessage `json:"content"`
	}
	if err := json.Unmarshal(raw, &direct); err == nil && len(direct.Content) > 0 {
		raw = direct.Content
	}

	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return strings.TrimSpace(s)
	}

	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return ""
	}
	var parts []string
	for _, b := range blocks {
		if b.Text != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

// sessionIDFromPath pulls the UUID out of a rollout filename so a session still
// has an identity when session_meta is absent.
func sessionIDFromPath(path string) string {
	if m := rolloutUUIDRe.FindStringSubmatch(filepath.Base(path)); m != nil {
		return m[1]
	}
	return ""
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func codexBase() (string, bool) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", false
	}
	return filepath.Join(home, ".codex"), true
}
