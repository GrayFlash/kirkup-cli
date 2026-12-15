package retro

import (
	"fmt"
	"io"
	"math"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	barWidth  = 20
	separator = " ─────────────────────────────────────────────────────────────────"
)

// Render writes the full retrospective summary to w.
func Render(w io.Writer, s *Summary) error {
	ew := &errWriter{w: w}
	if s.TotalPrompts == 0 {
		ew.println("no events found for this period")
		return ew.err
	}
	renderHeader(ew, s)
	renderProjects(ew, s)
	renderCategories(ew, s)
	renderAgents(ew, s)
	renderActors(ew, s)
	renderMachines(ew, s)
	renderContextSwitches(ew, s)
	renderDailyActivity(ew, s)
	return ew.err
}

// errWriter captures the first write error so callers don't check every call.
type errWriter struct {
	w   io.Writer
	err error
}

func (ew *errWriter) printf(format string, args ...any) {
	if ew.err != nil {
		return
	}
	_, ew.err = fmt.Fprintf(ew.w, format, args...)
}

func (ew *errWriter) println(args ...any) {
	if ew.err != nil {
		return
	}
	_, ew.err = fmt.Fprintln(ew.w, args...)
}

func renderHeader(ew *errWriter, s *Summary) {
	var title string
	if isSameWeek(s.From, s.To) {
		title = fmt.Sprintf("Week of %s — %s", s.From.Format("Jan 2"), s.To.Format("Jan 2, 2006"))
	} else if isSameMonth(s.From, s.To) {
		title = s.From.Format("January 2006")
	} else {
		title = fmt.Sprintf("%s — %s", s.From.Format("Jan 2, 2006"), s.To.Format("Jan 2, 2006"))
	}
	width := utf8.RuneCountInString(title) + 4
	ew.printf("\n╭%s╮\n", strings.Repeat("─", width))
	ew.printf("│  %s  │\n", title)
	ew.printf("╰%s╯\n\n", strings.Repeat("─", width))
}

func renderProjects(ew *errWriter, s *Summary) {
	ew.println(" Projects                          Sessions   Prompts   Est. Time")
	ew.println(separator)
	for _, p := range s.Projects {
		name := p.Name
		if name == "" {
			name = "(unknown)"
		}
		ew.printf(" %-34s %-10d %-9d %s\n", name, p.Sessions, p.Prompts, FmtDuration(p.EstTime))
		for _, b := range p.Branches {
			ew.printf("   %-32s %d prompts\n", "  "+b.Name, b.Prompts)
		}
	}
	ew.println(separator)
	ew.printf(" %-34s %-10d %-9d %s\n", "Total", s.TotalSessions, s.TotalPrompts, FmtDuration(s.TotalEstTime))
	ew.println()
}

func renderCategories(ew *errWriter, s *Summary) {
	if len(s.Categories) == 0 {
		return
	}
	if s.TotalPrompts > 0 && s.ClassifiedPrompts < s.TotalPrompts {
		coverage := float64(s.ClassifiedPrompts) / float64(s.TotalPrompts) * 100
		ew.printf(" By Category  (of the %.0f%% of prompts that matched a rule)\n", coverage)
	} else {
		ew.println(" By Category")
	}
	ew.println(separator)
	for _, c := range s.Categories {
		ew.printf(" %-16s %s  %.0f%%\n", c.Category, bar(c.Percent), c.Percent)
	}
	ew.println()
}

func renderActors(ew *errWriter, s *Summary) {
	if len(s.Actors) == 0 {
		return
	}
	ew.println(" By Actor")
	ew.println(separator)
	for _, a := range s.Actors {
		ew.printf(" %-16s %s  %.0f%%  (%d)\n", a.Actor, bar(a.Percent), a.Percent, a.Count)
	}
	ew.println()
}

func renderMachines(ew *errWriter, s *Summary) {
	if len(s.Machines) == 0 {
		return
	}
	ew.println(" By Machine")
	ew.println(separator)
	width := 16
	for _, m := range s.Machines {
		if len(m.Machine) > width {
			width = len(m.Machine)
		}
	}
	for _, m := range s.Machines {
		ew.printf(" %-*s %s  %.0f%%  (%d)\n", width, m.Machine, bar(m.Percent), m.Percent, m.Count)
	}
	ew.println()
}

func renderAgents(ew *errWriter, s *Summary) {
	if len(s.Agents) == 0 {
		return
	}
	ew.println(" By Agent")
	ew.println(separator)
	for _, a := range s.Agents {
		ew.printf(" %-16s %s  %.0f%%\n", a.Agent, bar(a.Percent), a.Percent)
	}
	ew.println()
}

func renderContextSwitches(ew *errWriter, s *Summary) {
	if len(s.Daily) == 0 {
		return
	}
	ew.println(" Context Switches (project changes within a day)")
	ew.println(separator)

	var parts []string
	total := 0
	for _, d := range s.Daily {
		parts = append(parts, fmt.Sprintf("%s: %d", d.Date.Format("Mon"), d.ContextSwitches))
		total += d.ContextSwitches
	}
	avg := float64(total) / float64(len(s.Daily))
	ew.printf(" %s\n", strings.Join(parts, "  "))
	ew.printf(" Avg: %.1f switches/day\n\n", avg)
}

func renderDailyActivity(ew *errWriter, s *Summary) {
	if len(s.Daily) == 0 {
		return
	}
	ew.println(" Daily Activity")
	ew.println(separator)

	maxPrompts := 0
	for _, d := range s.Daily {
		if d.Prompts > maxPrompts {
			maxPrompts = d.Prompts
		}
	}
	for _, d := range s.Daily {
		pct := 0.0
		if maxPrompts > 0 {
			pct = float64(d.Prompts) / float64(maxPrompts) * 100
		}
		ew.printf(" %-4s %s  %d prompts\n", d.Date.Format("Mon"), bar(pct), d.Prompts)
	}
	ew.println()
}

// bar renders a fixed-width bar chart segment.
func bar(percent float64) string {
	filled := int(math.Round(percent / 100 * barWidth))
	if filled < 0 {
		filled = 0
	}
	if filled > barWidth {
		filled = barWidth
	}
	return strings.Repeat("█", filled) + strings.Repeat("░", barWidth-filled)
}

// fmtDuration formats a duration as "~Xh" or "~Xm".
func FmtDuration(d time.Duration) string {
	h := d.Hours()
	if h >= 1 {
		return fmt.Sprintf("~%.1fh", h)
	}
	return fmt.Sprintf("~%.0fm", d.Minutes())
}

func isSameWeek(a, b time.Time) bool {
	ay, aw := a.ISOWeek()
	by, bw := b.ISOWeek()
	return ay == by && aw == bw
}

func isSameMonth(a, b time.Time) bool {
	return a.Year() == b.Year() && a.Month() == b.Month()
}
