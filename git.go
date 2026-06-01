package main

import (
	"fmt"
	"os/exec"
	"strings"
)

// git.go is the input side: where does the diff glance reviews come from?
//
// Default: `git diff --cached`, the staged changes, i.e. exactly what your
// next `git commit` will record. That's the moment glance is built for. Reading
// the staged diff (not the working tree, not the last commit) is what makes it
// honest as a pre-commit hook: it reviews what you're about to ship, nothing more.

// stagedDiff returns the unified diff of currently-staged changes.
func stagedDiff() (string, error) {
	// -U3 gives 3 lines of context around each hunk; the model uses that
	// surrounding code, so a little context materially improves findings.
	out, err := exec.Command("git", "diff", "--cached", "-U3").Output()
	if err != nil {
		return "", fmt.Errorf("git diff --cached failed (are you in a git repo with staged changes?): %w", err)
	}
	return string(out), nil
}

// repoRoot resolves the top level of the current git repo. Grounding (ground.go)
// reads source files relative to this, so we resolve it once and pass it down
// rather than shelling out per file.
func repoRoot() (string, error) {
	out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return "", fmt.Errorf("not inside a git repository: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}
