package cmd

import (
	"context"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/GrayFlash/kirkup-cli/agent"
	"github.com/GrayFlash/kirkup-cli/store"
)

var doctorCmd = &cobra.Command{
	Use:   "doctor",
	Short: "Check each agent adapter against the logs actually on this machine",
	Long: `Reports, per agent, how many log files kirkup can see and how many prompt
events it can parse out of them.

Agent log formats change without warning, and the failure is quiet: the adapter
keeps compiling and simply stops returning events. An agent that is installed
with log files present but zero events parsed is the signature of that, and
doctor flags it rather than letting a retro quietly go empty.`,
	RunE: runDoctor,
}

func init() {
	rootCmd.AddCommand(doctorCmd)
}

// adapterReport is what doctor learns about one agent.
type adapterReport struct {
	name       string
	detected   bool
	files      int
	compressed int
	events     int
	newest     time.Time
	parseErrs  int
}

// verdict summarises a report as a status word and an explanation.
func (r adapterReport) verdict() (string, string) {
	switch {
	case !r.detected && r.files == 0:
		return "skip", "not installed"
	case r.files == 0:
		return "warn", "installed, but no log files matched"
	case r.events == 0:
		return "FAIL", fmt.Sprintf("%s, but nothing parsed — likely a log format change", plural(r.files, "log file"))
	case r.parseErrs > 0:
		return "warn", fmt.Sprintf("%s, %s failed to parse",
			plural(r.events, "event"), plural(r.parseErrs, "file"))
	default:
		return "ok", fmt.Sprintf("%s from %s", plural(r.events, "event"), plural(r.files, "file"))
	}
}

func runDoctor(cmd *cobra.Command, _ []string) error {
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}

	reports := make([]adapterReport, 0)
	for _, a := range agent.DefaultRegistry().All() {
		reports = append(reports, inspect(ctx, a))
	}

	fmt.Println()
	fmt.Println("agent log sources")
	fmt.Println(strings.Repeat("─", 72))

	var failures int
	for _, r := range reports {
		status, detail := r.verdict()
		if status == "FAIL" {
			failures++
		}
		fmt.Printf("  %-5s %-14s %s\n", status, r.name, detail)
		if !r.newest.IsZero() {
			fmt.Printf("        %-14s newest event %s\n", "", r.newest.Format("2006-01-02 15:04"))
		}
		if r.compressed > 0 {
			fmt.Printf("        %-14s %s skipped (.zst history is not read)\n",
				"", plural(r.compressed, "compressed file"))
		}
	}

	fmt.Println(strings.Repeat("─", 72))

	reportOTLP()

	if failures > 0 {
		fmt.Printf("\n%s found logs but parsed nothing. Please open an issue with\n"+
			"the agent name and version: https://github.com/GrayFlash/kirkup-cli/issues\n\n",
			plural(failures, "adapter"))
	}
	return nil
}

// inspect walks an adapter's globs and tries to parse everything it matches.
func inspect(ctx context.Context, a agent.Adapter) adapterReport {
	r := adapterReport{name: a.Name(), detected: a.Detect()}

	seen := make(map[string]struct{})
	for _, g := range a.WatchGlobs() {
		matches, err := filepath.Glob(g)
		if err != nil {
			continue
		}
		// Count sibling compressed history so the gap is visible.
		if zsts, err := filepath.Glob(g + ".zst"); err == nil {
			r.compressed += len(zsts)
		}

		for _, path := range matches {
			if _, dup := seen[path]; dup {
				continue
			}
			seen[path] = struct{}{}
			r.files++

			events, err := a.Events(ctx, path)
			if err != nil {
				r.parseErrs++
				continue
			}
			r.events += len(events)
			for _, e := range events {
				if e.Timestamp.After(r.newest) {
					r.newest = e.Timestamp
				}
			}
		}
	}

	return r
}

// plural renders a count with its noun, pluralised with a trailing "s".
func plural(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// reportOTLP shows whether the receiver is enabled and what it has collected.
func reportOTLP() {
	cfg, err := loadConfig()
	if err != nil {
		return
	}

	fmt.Println()
	fmt.Println("otlp receiver")
	fmt.Println(strings.Repeat("─", 72))

	if !cfg.Receivers.OTLP.Enabled {
		fmt.Printf("  %-5s %-14s %s\n", "off", "otlp", "disabled — set receivers.otlp.enabled: true")
		fmt.Println(strings.Repeat("─", 72))
		return
	}

	status, detail := "ok", "listening on "+cfg.Receivers.OTLP.Listen
	if err := probe(cfg.Receivers.OTLP.Listen); err != nil {
		status, detail = "warn", "enabled but not reachable at "+cfg.Receivers.OTLP.Listen+" (is the daemon running?)"
	}
	fmt.Printf("  %-5s %-14s %s\n", status, "otlp", detail)

	if n, newest, err := otlpStats(); err == nil {
		fmt.Printf("        %-14s %s received\n", "", plural(n, "event"))
		if !newest.IsZero() {
			fmt.Printf("        %-14s newest event %s\n", "", newest.Format("2006-01-02 15:04"))
		}
	}
	fmt.Println(strings.Repeat("─", 72))
	fmt.Printf("\n  point an agent at it with:\n"+
		"    export OTEL_EXPORTER_OTLP_PROTOCOL=http/json\n"+
		"    export OTEL_EXPORTER_OTLP_ENDPOINT=http://%s\n",
		cfg.Receivers.OTLP.Listen)
}

func probe(addr string) error {
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		return err
	}
	return conn.Close()
}

// otlpStats counts events that arrived over OTLP rather than from a log file.
func otlpStats() (int, time.Time, error) {
	cfg, err := loadConfig()
	if err != nil {
		return 0, time.Time{}, err
	}
	s, err := openStore(cfg)
	if err != nil {
		return 0, time.Time{}, err
	}
	defer func() { _ = s.Close() }()

	events, err := s.QueryPromptEvents(context.Background(), store.EventFilter{})
	if err != nil {
		return 0, time.Time{}, err
	}

	var n int
	var newest time.Time
	for _, e := range events {
		if e.RawSource != "otlp" {
			continue
		}
		n++
		if e.Timestamp.After(newest) {
			newest = e.Timestamp
		}
	}
	return n, newest, nil
}
