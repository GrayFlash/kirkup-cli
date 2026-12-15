package agent

import (
	"github.com/GrayFlash/kirkup-cli/agent/claude"
	"github.com/GrayFlash/kirkup-cli/agent/codex"
	"github.com/GrayFlash/kirkup-cli/agent/copilot"
	"github.com/GrayFlash/kirkup-cli/agent/cursor"
	"github.com/GrayFlash/kirkup-cli/agent/gemini"
)

// DefaultRegistry returns every adapter kirkup ships with.
//
// This is the single place agents are registered. Adding support for a new
// agent should mean writing an adapter and adding one line here — the commands
// all build their registry from this function so none of them can drift out of
// sync with the others.
func DefaultRegistry() *Registry {
	return NewRegistry(
		claude.New(),
		codex.New(),
		copilot.New(),
		gemini.New(),
		cursor.New(),
	)
}
