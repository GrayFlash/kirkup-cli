package agenttest_test

import (
	"testing"

	"github.com/GrayFlash/kirkup-cli/agent/agenttest"
	"github.com/GrayFlash/kirkup-cli/agent/claude"
	"github.com/GrayFlash/kirkup-cli/agent/codex"
	"github.com/GrayFlash/kirkup-cli/agent/copilot"
	"github.com/GrayFlash/kirkup-cli/agent/cursor"
	"github.com/GrayFlash/kirkup-cli/agent/gemini"
)

// TestAllAdaptersRobustness runs every registered adapter through the same
// invariants, so a new adapter cannot be added without meeting them.
func TestAllAdaptersRobustness(t *testing.T) {
	t.Run("claude", func(t *testing.T) { agenttest.RunRobustness(t, claude.New()) })
	t.Run("gemini", func(t *testing.T) { agenttest.RunRobustness(t, gemini.New()) })
	t.Run("cursor", func(t *testing.T) { agenttest.RunRobustness(t, cursor.New()) })
	t.Run("codex", func(t *testing.T) { agenttest.RunRobustness(t, codex.New()) })
	t.Run("copilot", func(t *testing.T) { agenttest.RunRobustness(t, copilot.New()) })
}
