package claude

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

// Adapter collects prompt events from Claude Code JSONL session logs.
type Adapter struct{}

func New() *Adapter { return &Adapter{} }

func (a *Adapter) Name() string { return "claude-code" }

func (a *Adapter) Detect() bool {
	base, ok := claudeBase()
	if !ok {
		return false
	}
	_, err := os.Stat(filepath.Join(base, "projects"))
	return err == nil
}

func (a *Adapter) WatchGlobs() []string {
	base, ok := claudeBase()
	if !ok {
		return nil
	}
	return []string{
		filepath.Join(base, "projects", "*", "*.jsonl"),
		filepath.Join(base, "history.jsonl"),
	}
}

// logEntry represents a single line in a Claude Code JSONL session file.
type logEntry struct {
	Type        string    `json:"type"`
	UUID        string    `json:"uuid"`
	Timestamp   time.Time `json:"timestamp"`
	CWD         string    `json:"cwd"`
	SessionID   string    `json:"sessionId"`
	GitBranch   string    `json:"gitBranch"`
	IsSidechain bool      `json:"isSidechain"`
	Message     struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

func (a *Adapter) Events(ctx context.Context, path string) ([]models.PromptEvent, error) {
	if filepath.Base(path) == "history.jsonl" {
		return a.historyEvents(ctx, path)
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	var events []models.PromptEvent
	scanner := bufio.NewScanner(f)
	// Claude JSONL lines can be long; increase buffer to 1 MB.
	buf := make([]byte, 0, 64*1024)
	scanner.Buffer(buf, 1024*1024)

	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}

		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}

		var entry logEntry
		if err := json.Unmarshal(line, &entry); err != nil {
			continue
		}

		if entry.Type != "user" || entry.IsSidechain {
			continue
		}

		prompt := cleanPrompt(extractPrompt(entry.Message.Content))
		if prompt == "" {
			continue
		}

		events = append(events, models.PromptEvent{
			Timestamp:  entry.Timestamp,
			Agent:      a.Name(),
			Actor:      models.ActorHuman,
			SessionID:  entry.SessionID,
			Prompt:     prompt,
			WorkingDir: entry.CWD,
			GitBranch:  normaliseBranch(entry.GitBranch),
		})
	}

	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return events, nil
}

// extractPrompt pulls the human-readable text from a message content field.
// Content may be a plain string or a JSON array of content blocks.
// Returns "" when the content contains only tool_result blocks (no real prompt).
func extractPrompt(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}

	// Try plain string first.
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}

	// Try array of content blocks.
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return ""
	}

	for _, b := range blocks {
		if b.Type == "text" && b.Text != "" {
			return b.Text
		}
	}
	return ""
}

// claudeBase returns the ~/.claude directory.
func claudeBase() (string, bool) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", false
	}
	return filepath.Join(home, ".claude"), true
}

// noiseTags wrap content Claude Code injects into the user turn that the user
// never typed: CLI plumbing, local command output, and context reminders.
// Their contents are dropped wholesale.
var noiseTags = []string{
	"local-command-caveat",
	"local-command-stdout",
	"local-command-stderr",
	"command-message",
	"command-args",
	"command-contents",
	"system-reminder",
}

var (
	noiseRes      = buildNoiseRes()
	commandNameRe = regexp.MustCompile(`(?s)<command-name>(.*?)</command-name>`)
)

func buildNoiseRes() []*regexp.Regexp {
	res := make([]*regexp.Regexp, 0, len(noiseTags))
	for _, tag := range noiseTags {
		res = append(res, regexp.MustCompile(`(?s)<`+tag+`>.*?</`+tag+`>`))
	}
	return res
}

// cleanPrompt strips Claude Code's injected wrappers from a user turn, leaving
// only what the user actually typed.
//
// A turn can mix the two freely — a real question with a slash command and its
// stdout appended — so the tags are removed inline rather than by discarding the
// whole entry. Slash commands are a genuine user action, so they survive as a
// normalised "/name" instead of vanishing with their wrapper; a turn that was
// nothing but plumbing reduces to "" and is dropped by the caller.
func cleanPrompt(s string) string {
	if s == "" {
		return ""
	}

	var cmds []string
	for _, m := range commandNameRe.FindAllStringSubmatch(s, -1) {
		name := strings.TrimSpace(m[1])
		if name == "" {
			continue
		}
		if !strings.HasPrefix(name, "/") {
			name = "/" + name
		}
		cmds = append(cmds, name)
	}
	s = commandNameRe.ReplaceAllString(s, "")

	for _, re := range noiseRes {
		s = re.ReplaceAllString(s, "")
	}

	if s = strings.TrimSpace(s); s != "" {
		return s
	}
	return strings.Join(cmds, " ")
}

// normaliseBranch drops Claude Code's placeholder branch value.
//
// Claude Code writes the literal "HEAD" when the working directory is not a git
// repository, which is indistinguishable from a detached HEAD and useless to
// group a retro by. Returning "" lets the collector resolve the real branch from
// the working directory instead of passing the placeholder straight through.
func normaliseBranch(b string) string {
	if b == "HEAD" {
		return ""
	}
	return b
}

// SourceHistory marks events recovered from history.jsonl, which records no
// branch. The collector uses it to avoid back-filling today's branch onto a
// prompt from months ago.
const SourceHistory = "claude-history"

// historyEntry is a line in ~/.claude/history.jsonl.
type historyEntry struct {
	Display        string `json:"display"`
	Timestamp      int64  `json:"timestamp"`
	Project        string `json:"project"`
	SessionID      string `json:"sessionId"`
	PastedContents map[string]struct {
		Type    string `json:"type"`
		Content string `json:"content"`
	} `json:"pastedContents"`
}

// historyEvents reads ~/.claude/history.jsonl, which records prompts as typed
// and outlives the session transcripts — Claude Code prunes those on a retention
// schedule.
//
// Entries are skipped while their transcript still exists: the two sources
// timestamp the same prompt differently, so ingesting both would double-count.
func (a *Adapter) historyEvents(_ context.Context, path string) ([]models.PromptEvent, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	transcripts := transcriptSessions(filepath.Dir(path))

	var events []models.PromptEvent
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}

		var entry historyEntry
		if err := json.Unmarshal(line, &entry); err != nil {
			continue
		}
		if entry.Timestamp <= 0 {
			continue
		}
		if _, ok := transcripts[entry.SessionID]; ok {
			continue
		}

		prompt := cleanPrompt(expandPastes(entry))
		if prompt == "" {
			continue
		}

		events = append(events, models.PromptEvent{
			Timestamp:  time.UnixMilli(entry.Timestamp).UTC(),
			Agent:      a.Name(),
			Actor:      models.ActorHuman,
			SessionID:  entry.SessionID,
			Prompt:     prompt,
			WorkingDir: entry.Project,
			RawSource:  SourceHistory,
		})
	}

	return events, scanner.Err()
}

// pastePlaceholder matches the marker history.jsonl leaves in place of pasted text.
var pastePlaceholder = regexp.MustCompile(`\[Pasted text #(\d+)(?: \+\d+ lines)?\]`)

// expandPastes substitutes stored paste content back into the prompt.
func expandPastes(e historyEntry) string {
	if len(e.PastedContents) == 0 {
		return e.Display
	}
	return pastePlaceholder.ReplaceAllStringFunc(e.Display, func(m string) string {
		idx := pastePlaceholder.FindStringSubmatch(m)
		if len(idx) < 2 {
			return m
		}
		if paste, ok := e.PastedContents[idx[1]]; ok && paste.Content != "" {
			return paste.Content
		}
		return m
	})
}

// transcriptSessions returns the session ids that still have a transcript file.
func transcriptSessions(base string) map[string]struct{} {
	out := make(map[string]struct{})
	matches, err := filepath.Glob(filepath.Join(base, "projects", "*", "*.jsonl"))
	if err != nil {
		return out
	}
	for _, m := range matches {
		id := strings.TrimSuffix(filepath.Base(m), ".jsonl")
		out[id] = struct{}{}
	}
	return out
}
