// Package otlp receives OpenTelemetry GenAI signals over OTLP/HTTP JSON.
package otlp

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/GrayFlash/kirkup-cli/models"
)

// OTLP/JSON wire types, narrowed to the fields kirkup reads.

type anyValue struct {
	StringValue *string   `json:"stringValue,omitempty"`
	IntValue    *string   `json:"intValue,omitempty"`
	BoolValue   *bool     `json:"boolValue,omitempty"`
	DoubleValue *float64  `json:"doubleValue,omitempty"`
	ArrayValue  *arrayVal `json:"arrayValue,omitempty"`
}

type arrayVal struct {
	Values []anyValue `json:"values"`
}

type keyValue struct {
	Key   string   `json:"key"`
	Value anyValue `json:"value"`
}

type resource struct {
	Attributes []keyValue `json:"attributes"`
}

type logRecord struct {
	TimeUnixNano         string     `json:"timeUnixNano"`
	ObservedTimeUnixNano string     `json:"observedTimeUnixNano"`
	Body                 anyValue   `json:"body"`
	Attributes           []keyValue `json:"attributes"`
}

type span struct {
	Name              string     `json:"name"`
	TraceID           string     `json:"traceId"`
	SpanID            string     `json:"spanId"`
	StartTimeUnixNano string     `json:"startTimeUnixNano"`
	Attributes        []keyValue `json:"attributes"`
}

type logsPayload struct {
	ResourceLogs []struct {
		Resource  resource `json:"resource"`
		ScopeLogs []struct {
			LogRecords []logRecord `json:"logRecords"`
		} `json:"scopeLogs"`
	} `json:"resourceLogs"`
}

type tracesPayload struct {
	ResourceSpans []struct {
		Resource   resource `json:"resource"`
		ScopeSpans []struct {
			Spans []span `json:"spans"`
		} `json:"scopeSpans"`
	} `json:"resourceSpans"`
}

// attrs flattens OTLP key/value pairs into a plain map.
type attrs map[string]string

func newAttrs(kvs ...[]keyValue) attrs {
	a := make(attrs)
	for _, kv := range kvs {
		for _, pair := range kv {
			if v := stringify(pair.Value); v != "" {
				a[pair.Key] = v
			}
		}
	}
	return a
}

func (a attrs) first(keys ...string) string {
	for _, k := range keys {
		if v, ok := a[k]; ok && v != "" {
			return v
		}
	}
	return ""
}

func stringify(v anyValue) string {
	switch {
	case v.StringValue != nil:
		return *v.StringValue
	case v.IntValue != nil:
		return *v.IntValue
	case v.BoolValue != nil:
		return strconv.FormatBool(*v.BoolValue)
	case v.DoubleValue != nil:
		return strconv.FormatFloat(*v.DoubleValue, 'f', -1, 64)
	case v.ArrayValue != nil:
		parts := make([]string, 0, len(v.ArrayValue.Values))
		for _, item := range v.ArrayValue.Values {
			if s := stringify(item); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

func parseNano(s string) time.Time {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return time.Time{}
	}
	return time.Unix(0, n).UTC()
}

// ParseLogs extracts prompt events from an OTLP/JSON logs request body.
func ParseLogs(body []byte) ([]models.PromptEvent, error) {
	var p logsPayload
	if err := json.Unmarshal(body, &p); err != nil {
		return nil, err
	}

	var events []models.PromptEvent
	for _, rl := range p.ResourceLogs {
		res := newAttrs(rl.Resource.Attributes)
		for _, sl := range rl.ScopeLogs {
			for _, rec := range sl.LogRecords {
				a := newAttrs(rl.Resource.Attributes, rec.Attributes)

				prompt := a.first(promptKeys...)
				if prompt == "" {
					prompt = stringify(rec.Body)
				}
				if strings.TrimSpace(prompt) == "" {
					continue
				}

				ts := parseNano(rec.TimeUnixNano)
				if ts.IsZero() {
					ts = parseNano(rec.ObservedTimeUnixNano)
				}
				if ts.IsZero() {
					continue
				}

				events = append(events, buildEvent(res, a, prompt, ts))
			}
		}
	}
	return events, nil
}

// ParseTraces extracts prompt events from an OTLP/JSON traces request body.
func ParseTraces(body []byte) ([]models.PromptEvent, error) {
	var p tracesPayload
	if err := json.Unmarshal(body, &p); err != nil {
		return nil, err
	}

	var events []models.PromptEvent
	for _, rs := range p.ResourceSpans {
		res := newAttrs(rs.Resource.Attributes)
		for _, ss := range rs.ScopeSpans {
			for _, sp := range ss.Spans {
				a := newAttrs(rs.Resource.Attributes, sp.Attributes)

				prompt := a.first(promptKeys...)
				if strings.TrimSpace(prompt) == "" {
					continue
				}

				ts := parseNano(sp.StartTimeUnixNano)
				if ts.IsZero() {
					continue
				}

				e := buildEvent(res, a, prompt, ts)
				if e.SessionID == "" {
					e.SessionID = sp.TraceID
				}
				events = append(events, e)
			}
		}
	}
	return events, nil
}

// promptKeys are the attributes that may carry user-typed text, most specific first.
var promptKeys = []string{
	"gen_ai.prompt",
	"gen_ai.user.message",
	"gen_ai.input.messages",
	"claude_code.user_prompt",
	"user_prompt",
	"prompt",
}

func buildEvent(res, a attrs, prompt string, ts time.Time) models.PromptEvent {
	return models.PromptEvent{
		Timestamp: ts,
		Agent:     agentName(res, a),
		Actor:     actorFor(a),
		Machine:   res.first("host.name", "host.id", "k8s.node.name", "service.instance.id"),
		SessionID: a.first("gen_ai.conversation.id", "session.id", "gen_ai.agent.id"),
		Prompt:    strings.TrimSpace(prompt),
		WorkingDir: a.first("gen_ai.workspace.path", "workspace.path",
			"cwd", "working_dir", "code.workspace.root"),
		GitBranch: a.first("vcs.repository.ref.name", "git.branch", "git_branch"),
		GitRemote: a.first("vcs.repository.url.full", "git.remote", "git_remote"),
		RawSource: "otlp",
	}
}

func agentName(res, a attrs) string {
	if n := res.first("service.name"); n != "" {
		return n
	}
	if n := a.first("gen_ai.agent.name", "gen_ai.provider.name", "gen_ai.system"); n != "" {
		return n
	}
	return "otlp"
}

// Agent-initiated operations per the GenAI semantic conventions. Anything else
// carrying prompt text is treated as human-initiated.
var agentOperations = map[string]bool{
	"execute_tool":    true,
	"retrieval":       true,
	"plan":            true,
	"invoke_workflow": true,
}

func actorFor(a attrs) string {
	if v := a.first("kirkup.actor"); v != "" {
		return v
	}
	op := a.first("gen_ai.operation.name")
	if agentOperations[op] {
		return models.ActorAgent
	}
	if a.first("gen_ai.agent.parent.id", "gen_ai.subagent.id") != "" {
		return models.ActorAgent
	}
	return models.ActorHuman
}
