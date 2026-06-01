package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
)

type demoDiffLine struct {
	Kind    string `json:"kind"`
	OldLine int    `json:"oldLine,omitempty"`
	NewLine int    `json:"newLine,omitempty"`
	Text    string `json:"text"`
}

type demoResponse struct {
	Diff      []demoDiffLine `json:"diff"`
	DiffText  string         `json:"diffText"`
	Raw       []Finding      `json:"rawFindings"`
	Kept      []Finding      `json:"keptFindings"`
	Grounding string         `json:"grounding"`
	Terminal  string         `json:"terminal"`
	Stats     map[string]int `json:"stats"`
}

type demoReviewRequest struct {
	Diff string `json:"diff"`
}

func maybeRunDemoServer(args []string) bool {
	addr := "127.0.0.1:5192"
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--demo-server":
		case "--addr":
			if i+1 < len(args) {
				addr = args[i+1]
				i++
			}
		}
	}
	if !containsArg(args, "--demo-server") {
		return false
	}
	if err := runDemoServer(addr); err != nil {
		fmt.Fprintf(os.Stderr, "glance demo: %v\n", err)
		os.Exit(2)
	}
	return true
}

func containsArg(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}

func runDemoServer(addr string) error {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/review", demoReviewHandler)
	mux.HandleFunc("/api/sample-diff", demoSampleDiffHandler)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/demo/", http.StatusFound)
			return
		}
		http.FileServer(http.Dir(".")).ServeHTTP(w, r)
	})

	fmt.Printf("glance demo server: http://%s/demo/\n", addr)
	return http.ListenAndServe(addr, mux)
}

func demoReviewHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	diffText := ""
	if r.Method == http.MethodPost {
		var req demoReviewRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && err != io.EOF {
			http.Error(w, "invalid json body", http.StatusBadRequest)
			return
		}
		diffText = req.Diff
	}
	if strings.TrimSpace(diffText) == "" {
		diff, err := os.ReadFile("testdata/complex.diff")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		diffText = string(diff)
	}

	ground, _ := os.ReadFile("testdata/utils.py")
	lines := parseDemoDiff(diffText)
	raw := demoFindings(lines, diffText)
	kept := filterAndRank(raw, defaultMinConf)
	if raw == nil {
		raw = []Finding{}
	}
	if kept == nil {
		kept = []Finding{}
	}
	stats := countDemoLines(lines, raw, kept)
	terminal := "glance: no blocking issues found\nexit code: 0\n"
	if len(kept) > 0 {
		terminal = demoTerminal(kept[0])
	}

	resp := demoResponse{
		Diff:      lines,
		DiffText:  diffText,
		Raw:       raw,
		Kept:      kept,
		Grounding: strings.TrimSpace(string(ground)),
		Terminal:  terminal,
		Stats:     stats,
	}

	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func demoSampleDiffHandler(w http.ResponseWriter, r *http.Request) {
	diff, err := os.ReadFile("testdata/complex.diff")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("content-type", "text/plain; charset=utf-8")
	_, _ = w.Write(diff)
}

var hunkRe = regexp.MustCompile(`@@ -(\d+),?\d* \+(\d+),?\d* @@`)

func parseDemoDiff(diff string) []demoDiffLine {
	oldLine, newLine := 0, 0
	var out []demoDiffLine
	for _, raw := range strings.Split(diff, "\n") {
		if raw == "" || strings.HasPrefix(raw, "diff --git") || strings.HasPrefix(raw, "index ") || strings.HasPrefix(raw, "+++") || strings.HasPrefix(raw, "---") {
			continue
		}
		if m := hunkRe.FindStringSubmatch(raw); m != nil {
			oldLine, _ = strconv.Atoi(m[1])
			newLine, _ = strconv.Atoi(m[2])
			out = append(out, demoDiffLine{Kind: "meta", Text: raw})
			continue
		}
		switch raw[0] {
		case '+':
			out = append(out, demoDiffLine{Kind: "added", NewLine: newLine, Text: raw[1:]})
			newLine++
		case '-':
			out = append(out, demoDiffLine{Kind: "removed", OldLine: oldLine, Text: raw[1:]})
			oldLine++
		default:
			out = append(out, demoDiffLine{Kind: "unchanged", OldLine: oldLine, NewLine: newLine, Text: strings.TrimPrefix(raw, " ")})
			oldLine++
			newLine++
		}
	}
	return out
}

func countDemoLines(lines []demoDiffLine, raw, kept []Finding) map[string]int {
	stats := map[string]int{"added": 0, "removed": 0, "unchanged": 0, "rawFindings": len(raw), "keptFindings": len(kept)}
	for _, line := range lines {
		if _, ok := stats[line.Kind]; ok {
			stats[line.Kind]++
		}
	}
	return stats
}

func demoFindings(lines []demoDiffLine, diffText string) []Finding {
	line := 1
	for _, item := range lines {
		if item.Kind == "added" && strings.Contains(item.Text, "calculate_total(") {
			line = item.NewLine
			break
		}
	}

	raw := []Finding{}
	if strings.Contains(diffText, "calculate_total(cart)") || strings.Contains(diffText, "calculate_total(items)") {
		raw = append(raw, Finding{
			File:       "app/checkout.py",
			Line:       line,
			Severity:   Blocker,
			Category:   "API mismatch",
			Message:    "calculate_total expects (items, tax_rate), but the diff calls it with only one argument.",
			Suggestion: "Pass tax_rate into calculate_total or keep the previous inline calculation.",
			Confidence: 0.96,
			Why:        "calculate_total(items, tax_rate) per testdata/utils.py:1",
		})
	}
	if strings.Contains(diffText, "# BUG:") {
		raw = append(raw, Finding{
			File:       "app/checkout.py",
			Line:       max(line-2, 1),
			Severity:   Nit,
			Category:   "comment",
			Message:    "The bug comment explains a known broken state and should not ship with the fix.",
			Suggestion: "Replace the comment with a test or remove it after fixing the call.",
			Confidence: 0.82,
		})
	}
	raw = append(raw, Finding{
		File:       "app/checkout.py",
		Line:       2,
		Severity:   Concern,
		Category:   "import",
		Message:    "The new helper import may be unused if the total calculation is reverted.",
		Suggestion: "Keep the import only if calculate_total remains in the final patch.",
		Confidence: 0.42,
	})
	return raw
}

func demoTerminal(f Finding) string {
	return fmt.Sprintf("BLOCKER  %s:%d  [%s]\n    %s\n    suggestion: %s\n    why: %s\n\nglance grounded against 1 local file\nexit code: 1\n",
		f.File, f.Line, f.Category, f.Message, f.Suggestion, f.Why)
}
