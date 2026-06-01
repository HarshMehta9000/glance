package main

import (
	"fmt"
	"os"
	"strings"
)

// main.go wires the five pieces together. The flow is deliberately linear, read
// the diff, ground it against local code, ask once, filter, print, set the exit
// code, because a tool you run on every commit should be trivially traceable.
//
//   staged diff  ─▶  local grounding  ─▶  one LLM call  ─▶  filter/rank  ─▶  print
//                                                                         └▶ exit 1 on blocker
//
// Exit codes are the contract that makes glance a pre-commit hook:
//   0  clean, or only concerns/nits        → commit proceeds
//   1  at least one blocker                → commit is stopped
//   2  glance itself failed (no API key, not a git repo, network) → never blocks
//      your commit on glance's own error; that'd be infuriating.

func loadConfig() (config, error) {
	cfg := config{
		apiKey:  os.Getenv("ANTHROPIC_API_KEY"),
		model:   envOr("GLANCE_MODEL", defaultModel),
		minConf: defaultMinConf,
	}
	if cfg.apiKey == "" {
		return cfg, fmt.Errorf("ANTHROPIC_API_KEY is not set")
	}
	// Flags are minimal on purpose. --explain is the only behavioral knob; a
	// bare path argument lets you point glance at a saved diff for testing.
	for _, arg := range os.Args[1:] {
		switch {
		case arg == "--explain":
			cfg.explain = true
		case arg == "-h", arg == "--help":
			return cfg, errHelp
		case !strings.HasPrefix(arg, "-"):
			cfg.diffPath = arg
		}
	}
	return cfg, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// errHelp is a sentinel so loadConfig can ask main to print usage and exit 0
// (asking for help is not an error condition).
var errHelp = fmt.Errorf("help requested")

const usage = `glance, a quiet, local pre-commit code reviewer

USAGE:
  glance [--explain] [path-to-diff]

  With no arguments, glance reviews your staged changes (git diff --cached).
  Pass a path to review a saved unified diff instead.

FLAGS:
  --explain   show the ground-truth evidence behind each finding
  -h, --help  show this help

ENV:
  ANTHROPIC_API_KEY   required
  GLANCE_MODEL        optional, defaults to ` + defaultModel + `

EXIT CODES:
  0  clean (or only concerns/nits)
  1  at least one blocker, commit should stop
  2  glance failed to run (never blocks your commit on its own error)

Use as a pre-commit hook: add ` + "`glance`" + ` to .git/hooks/pre-commit.`

func main() {
	if handled := maybeRunDemoServer(os.Args[1:]); handled {
		return
	}

	cfg, err := loadConfig()
	if err == errHelp {
		fmt.Println(usage)
		os.Exit(0)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "glance: %v\n", err)
		os.Exit(2)
	}

	root, err := repoRoot()
	if err != nil {
		fmt.Fprintf(os.Stderr, "glance: %v\n", err)
		os.Exit(2)
	}
	cfg.repoRoot = root

	// 1. Get the diff, staged by default, or a file the user pointed us at.
	var diff string
	if cfg.diffPath != "" {
		data, rerr := os.ReadFile(cfg.diffPath)
		if rerr != nil {
			fmt.Fprintf(os.Stderr, "glance: cannot read %s: %v\n", cfg.diffPath, rerr)
			os.Exit(2)
		}
		diff = string(data)
	} else {
		diff, err = stagedDiff()
		if err != nil {
			fmt.Fprintf(os.Stderr, "glance: %v\n", err)
			os.Exit(2)
		}
	}
	if strings.TrimSpace(diff) == "" {
		fmt.Println("glance: nothing staged to review.")
		os.Exit(0)
	}

	// 2. Ground it: pull the real local files the diff's imports point at.
	grounding, n := groundingContext(diff, cfg.repoRoot)

	// 3. Build the single user message and make the one call.
	msg := buildMessage(diff, grounding)
	payload, err := review(cfg, msg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "glance: %v\n", err)
		os.Exit(2)
	}

	// 4. Filter to signal, rank, print.
	kept := filterAndRank(payload.Findings, cfg.minConf)
	color := isTerminal(os.Stdout)
	fmt.Print(render(kept, cfg.explain, color))
	if n > 0 {
		fmt.Fprintf(os.Stderr, "%sglance grounded against %d local file(s)%s\n", dimIf(color), n, resetIf(color))
	}

	// 5. The exit code IS the product. Block the commit iff there's a blocker.
	if hasBlocker(kept) {
		os.Exit(1)
	}
	os.Exit(0)
}

// buildMessage assembles the prompt. Grounding goes in as a clearly-labeled
// "ground truth" block so the model knows to check the diff against it, not
// treat it as more code to review.
func buildMessage(diff, grounding string) string {
	var b strings.Builder
	b.WriteString("## PR diff\n```diff\n")
	b.WriteString(diff)
	b.WriteString("\n```\n\n")
	if grounding != "" {
		b.WriteString("## Local source (ground truth, check the diff's calls/imports against this)\n")
		b.WriteString(grounding)
		b.WriteString("\n\n")
	}
	b.WriteString("Review the diff. Return findings via submit_findings, or an empty list if it's clean.")
	return b.String()
}

func dimIf(color bool) string {
	if color {
		return cDim
	}
	return ""
}
func resetIf(color bool) string {
	if color {
		return cReset
	}
	return ""
}
