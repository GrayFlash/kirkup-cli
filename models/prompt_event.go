package models

import "time"

type PromptEvent struct {
	ID         string
	Timestamp  time.Time
	Agent      string
	Actor      string
	Machine    string
	SessionID  string
	Prompt     string
	Project    string
	GitBranch  string
	GitRemote  string
	WorkingDir string
	RawSource  string
	CreatedAt  time.Time
}

// Actor values describing who initiated a prompt.
const (
	ActorHuman = "human"
	ActorAgent = "agent"
)
