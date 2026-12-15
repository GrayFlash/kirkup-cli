package gemini

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/GrayFlash/kirkup-cli/models"
)

type Adapter struct{}

func New() *Adapter { return &Adapter{} }

func (a *Adapter) Name() string { return "gemini-cli" }

func (a *Adapter) Detect() bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	_, err = os.Stat(filepath.Join(home, ".gemini"))
	return err == nil
}

func (a *Adapter) WatchGlobs() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return []string{filepath.Join(home, ".gemini", "tmp", "*", "logs.json")}
}

func (a *Adapter) Events(ctx context.Context, path string) ([]models.PromptEvent, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	// Gemini creates logs.json before writing to it, and rewrites it whole.
	// Treating "not yet written" as an error makes the collector drop the file
	// on every poll until the agent happens to flush.
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil
	}

	var log struct {
		Entries []logEntry `json:"entries"`
	}
	if err := json.Unmarshal(data, &log); err != nil {
		return nil, err
	}

	cwd := readProjectRoot(path)

	var events []models.PromptEvent
	for _, e := range log.Entries {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}
		if e.Role != "user" {
			continue
		}
		ts, err := e.timestamp()
		if err != nil {
			continue
		}
		events = append(events, models.PromptEvent{
			Agent:      "gemini-cli",
			Actor:      models.ActorHuman,
			Timestamp:  ts,
			Prompt:     e.Content,
			WorkingDir: cwd,
			RawSource:  e.SessionID,
		})
	}
	return events, nil
}

type logEntry struct {
	SessionID string `json:"sessionId"`
	Role      string `json:"role"`
	Content   string `json:"content"`
	Time      string `json:"time"` // RFC3339
}

func (e logEntry) timestamp() (time.Time, error) {
	return time.Parse(time.RFC3339, e.Time)
}

func readProjectRoot(logsPath string) string {
	data, err := os.ReadFile(filepath.Join(filepath.Dir(logsPath), ".project_root"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}
