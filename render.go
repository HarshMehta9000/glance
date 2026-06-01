package main

import (
	"fmt"
	"sort"
	"strings"
)

// render.go decides what you actually see. This is where glance earns the word
// "quiet": the model hands us everything it found; we throw away the noise and
// show only signal. Two rules do all the work.

// ANSI colors. Kept tiny, a pre-commit tool prints to a terminal, so color is
// worth the handful of bytes; degrade to plain if output isn't a TTY (main.go).
const (
	cReset  = "\033[0m"
	cRed    = "\033[31m"
	cYellow = "\033[33m"
	cDim    = "\033[2m"
	cBold   = "\033[1m"
)

// filterAndRank applies glance's two opinions about what's worth your attention:
//
//  1. Confidence gate, drop anything the model wasn't sure about. A hedge you
//     have to evaluate yourself defeats the point of the tool.
//  2. Blocker-aware nit suppression, if there's a blocker, hide the nits. When
//     something is actually broken, nagging about naming is noise. This is
//     inherited from the parent project's synthesizer and it's still right.
//
// Returns the kept findings already grouped/sorted blocker → concern → nit.
func filterAndRank(all []Finding, minConf float64) []Finding {
	var kept []Finding
	for _, f := range all {
		if f.Confidence < minConf {
			continue // rule 1: below the floor, you never see it
		}
		kept = append(kept, f)
	}

	hasBlocker := false
	for _, f := range kept {
		if f.Severity == Blocker {
			hasBlocker = true
			break
		}
	}
	if hasBlocker { // rule 2: blockers present => drop the nits
		var pruned []Finding
		for _, f := range kept {
			if f.Severity != Nit {
				pruned = append(pruned, f)
			}
		}
		kept = pruned
	}

	rank := map[Severity]int{Blocker: 0, Concern: 1, Nit: 2}
	sort.SliceStable(kept, func(i, j int) bool {
		return rank[kept[i].Severity] < rank[kept[j].Severity]
	})
	return kept
}

// render prints the kept findings. `color` is false when stdout isn't a terminal
// (e.g. piped into a file or a CI log) so we don't litter ANSI escapes there.
func render(findings []Finding, explain, color bool) string {
	paint := func(c, s string) string {
		if !color {
			return s
		}
		return c + s + cReset
	}

	if len(findings) == 0 {
		// The happy path deserves a clear, friendly line, this is what you'll
		// see most commits, and it should feel like a green light, not silence.
		return paint(cDim, "glance: no blocking issues found ✓") + "\n"
	}

	var b strings.Builder
	label := map[Severity]string{
		Blocker: paint(cRed+cBold, "BLOCKER"),
		Concern: paint(cYellow, "CONCERN"),
		Nit:     paint(cDim, "nit"),
	}
	for _, f := range findings {
		fmt.Fprintf(&b, "%s  %s:%d  %s\n", label[f.Severity], f.File, f.Line, paint(cDim, "["+f.Category+"]"))
		fmt.Fprintf(&b, "    %s\n", f.Message)
		if f.Suggestion != "" {
			fmt.Fprintf(&b, "    %s %s\n", paint(cDim, "↳ suggestion:"), f.Suggestion)
		}
		// Feature 5 (--explain): show the ground-truth evidence so the finding
		// is auditable, not just assertive.
		if explain && f.Why != "" {
			fmt.Fprintf(&b, "    %s %s\n", paint(cDim, "↳ why:"), paint(cDim, f.Why))
		}
		b.WriteString("\n")
	}
	return b.String()
}

// hasBlocker reports whether any kept finding blocks the commit. main.go turns
// this into the process exit code, the single most important output of the
// whole tool, because it's what lets `glance` BE a pre-commit hook.
func hasBlocker(findings []Finding) bool {
	for _, f := range findings {
		if f.Severity == Blocker {
			return true
		}
	}
	return false
}
