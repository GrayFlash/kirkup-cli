# kirkup

Reads local log files from your AI coding agents and gives you a weekly retrospective from the terminal.

Named after 記録 (*kiroku*) — Japanese for "record."

> All data stays local — nothing leaves your machine.

Agent logs are not permanent. Claude Code prunes its own session transcripts on a retention
schedule, so by the time you want to look back at a month, the raw logs may already be gone.
kirkup's database is the durable copy.

---

## How it works

kirkup watches the log files written by your AI agents in the background. When you run a prompt in Gemini CLI, Cursor, or Claude Code, kirkup captures it along with git context (branch, remote) and the project it belongs to. No shell wrappers. No manual logging.

At the end of the week, run `kirkup retro` to see what you actually worked on.

---

## Supported agents

| Agent             | Log source                                          | Status |
|-------------------|-----------------------------------------------------|--------|
| Claude Code       | `~/.claude/projects/*/*.jsonl`                        | ✅ verified against real logs |
| Codex CLI         | `~/.codex/sessions/YYYY/MM/DD/rollout-*.jsonl`        | ⚠️ fixture-tested only |
| GitHub Copilot CLI| `~/.copilot/session-state/*/events.jsonl`             | ⚠️ fixture-tested only |
| Gemini CLI        | `~/.gemini/tmp/*/logs.json`                           | ⚠️ fixture-tested only |
| Cursor            | Cursor's SQLite state DB                              | ⚠️ fixture-tested only |

Every adapter passes the shared conformance suite in `agent/agenttest`, so an adapter that
stops parsing fails a test instead of returning nothing. "Verified" additionally means it has
been run against live logs from that agent.

Codex compresses older sessions to `.jsonl.zst`; those are not read, and `doctor` counts them.

## OTLP

Agents emit OpenTelemetry GenAI signals directly. kirkup receives them, which covers any
agent that speaks OTLP and any number of machines without a log adapter.

```yaml
receivers:
  otlp:
    enabled: true
    listen: 127.0.0.1:4318
```

Point an agent at it:

```sh
export OTEL_EXPORTER_OTLP_PROTOCOL=http/json
export OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318
```

JSON only — set the protocol or the exporter will send protobuf and get a 415.

Events carry `actor` (`human` or `agent`, from `gen_ai.operation.name`) and `machine` (from
`host.name`), so a retro separates what you asked for from what agents did on their own:

```
 By Actor
 ─────────────────────────────────────────────────────────────────
 agent            ██████████░░░░░░░░░░  50%  (3)
 human            ██████████░░░░░░░░░░  50%  (3)

 By Machine
 ─────────────────────────────────────────────────────────────────
 gcp-autonomous-vm █████████████░░░░░░░  67%  (4)
 mac-laptop        ███░░░░░░░░░░░░░░░░░  17%  (1)
```

Override the derived actor with a `kirkup.actor` attribute when a triggered run would
otherwise look human-initiated.

---

## Install

**Homebrew**
```sh
brew tap GrayFlash/taps
brew install kirkup
```

**Go**
```sh
go install github.com/GrayFlash/kirkup-cli@latest
```

---

## Quick start

```sh
kirkup init       # create config, init DB, detect agents
kirkup start      # start the background collector
kirkup classify   # tag events by category (rule-based, LLM support coming soon)
kirkup retro      # view this week's summary
```

---

## Commands

| Command              | Description                                      |
|----------------------|--------------------------------------------------|
| `kirkup init`        | Set up config and database                       |
| `kirkup start`       | Start the collector daemon                       |
| `kirkup stop`        | Stop the collector daemon                        |
| `kirkup status`      | Show daemon status and today's activity          |
| `kirkup retro`       | Weekly summary (use `--month`, `--from/--to`)    |
| `kirkup events`      | View raw events (`--today`, `--tail`)            |
| `kirkup classify`    | Run classifier on unclassified events            |
| `kirkup export`      | Export data as JSON                              |
| `kirkup agents`      | List supported agents and detection status       |
| `kirkup doctor`      | Check each adapter against your actual logs      |
| `kirkup tui`         | Open the terminal dashboard                      |

---

## Configuration

Config lives at `~/.kirkup/config.yaml` after `kirkup init`.

```yaml
store:
  driver: sqlite
  sqlite:
    path: ~/.kirkup/kirkup.db

agents:
  claude-code:
    enabled: true
  codex-cli:
    enabled: true
  copilot-cli:
    enabled: true
  gemini-cli:
    enabled: true
  cursor:
    enabled: true

receivers:
  otlp:
    enabled: false
    listen: 127.0.0.1:4318

classifier:
  mode: rules   # rules | llm | both

sessions:
  gap_threshold_minutes: 30
```

---

## License

MIT
