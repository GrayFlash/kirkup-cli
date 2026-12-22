# kirkup

Reads local log files from your AI coding agents and gives you a weekly retrospective from the terminal.

Named after 記録 (*kiroku*) — Japanese for "record."

> All data stays local — nothing leaves your machine.

---

## How it works

kirkup watches the log files written by your AI agents in the background. When you run a prompt in Gemini CLI, Cursor, or Claude Code, kirkup captures it along with git context (branch, remote) and the project it belongs to. No shell wrappers. No manual logging.

At the end of the week, run `kirkup retro` to see what you actually worked on.

---

## Supported agents

| Agent              | Log source                                     | Status |
|--------------------|------------------------------------------------|--------|
| Claude Code        | `~/.claude/projects/*/*.jsonl` + `history.jsonl`  | ✅ verified against real logs |
| Codex CLI          | `~/.codex/sessions/YYYY/MM/DD/rollout-*.jsonl`   | ⚠️ fixture-tested only |
| GitHub Copilot CLI | `~/.copilot/session-state/*/events.jsonl`        | ⚠️ fixture-tested only |
| Gemini CLI         | `~/.gemini/tmp/*/logs.json`                      | ⚠️ fixture-tested only |
| Cursor             | Cursor's SQLite state DB                         | ⚠️ fixture-tested only |

Every adapter passes the shared conformance suite in `agent/agenttest`, so an adapter that
stops parsing fails a test instead of returning nothing. "Verified" additionally means it has
been run against live logs from that agent.

Run `kirkup doctor` to check the adapters against the logs on *your* machine. A `FAIL` means
logs are present but nothing could be read out of them — what a format change looks like from
the outside.

Codex compresses older sessions to `.jsonl.zst`; those are not read, and `doctor` counts them.

---

## OTLP

Agents emit OpenTelemetry GenAI signals directly, so kirkup can receive them instead of
scraping a log format per agent. This covers any agent that speaks OTLP, on any number of
machines, without an adapter.

```yaml
receivers:
  otlp:
    enabled: true
    listen: 127.0.0.1:4318
```

```sh
export OTEL_EXPORTER_OTLP_PROTOCOL=http/json
export OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318
```

JSON only — set the protocol or the exporter sends protobuf and gets a 415.

Events carry `actor` (`human` or `agent`, from `gen_ai.operation.name`) and `machine` (from
`host.name`), so a retro separates what you asked for from what agents did on their own:

```
 By Actor
 ─────────────────────────────────────────────────────────────────
 human            ████████████████████  100%  (227)
 agent            ░░░░░░░░░░░░░░░░░░░░  0%  (1)
```

Set a `kirkup.actor` attribute to override the derived value when a triggered run would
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
  gemini-cli:
    enabled: true
  cursor:
    enabled: true
  claude-code:
    enabled: true

classifier:
  mode: rules   # rules | llm | both

sessions:
  gap_threshold_minutes: 30
```

---

## License

MIT
