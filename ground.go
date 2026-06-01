package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// ground.go is the whole reason glance exists.
//
// The project this is descended from was a webhook service: it only ever saw a
// diff. It could never check "you passed 3 args to a 2-arg function" because it
// didn't have the function, it wasn't running on the machine that has the code.
//
// glance runs locally, so it has something that service architecturally could
// not: your actual repo on disk. Before asking the model anything, we resolve
// the imports the diff touches and pull the REAL definitions off disk, then hand
// them to the model as ground truth. That's the upgrade, not more agents, more
// *grounding*, for free, because the files are right there.
//
// Scope note (KISS): v1 grounds Python only. Adding JS/Go resolvers later is a
// clean extension, but building them now would be flexibility nobody asked for.

// importRe matches `import x`, `import x.y`, and `from x.y import z` on added
// lines. We only care about the top-level module name (x), which is what maps
// to a file on disk.
var importRe = regexp.MustCompile(`^\s*(?:from\s+([\w.]+)\s+import\b|import\s+([\w.]+))`)

// addedLines returns just the `+` content lines from a unified diff, the code
// being introduced. We skip the `+++` file headers, which also start with `+`.
func addedLines(diff string) []string {
	var out []string
	for _, line := range strings.Split(diff, "\n") {
		if strings.HasPrefix(line, "+++") {
			continue
		}
		if strings.HasPrefix(line, "+") {
			out = append(out, strings.TrimPrefix(line, "+"))
		}
	}
	return out
}

// localModules extracts module names that resolve to first-party files in this
// repo. We don't try to ground third-party libs here (that was the parent
// project's Context7 trick), locally, the high-value, zero-cost win is the
// repo's own code, which is exactly what a hallucinated internal call would
// contradict.
func localModules(diff string) []string {
	seen := map[string]bool{}
	var mods []string
	for _, line := range addedLines(diff) {
		m := importRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		name := m[1]
		if name == "" {
			name = m[2]
		}
		top := strings.SplitN(name, ".", 2)[0]
		if top == "" || seen[top] {
			continue
		}
		seen[top] = true
		mods = append(mods, top)
	}
	return mods
}

// groundingContext walks the imports in the diff and, for each one that maps to
// a Python file actually present in the repo, reads that file's source so the
// model can check calls against the real definitions. Returns a single string
// block ready to drop into the prompt, plus how many files it found.
//
// Everything is bounded (maxGroundFiles, maxGroundBytes): a reviewer that blows
// the context window on a huge module is worse than one that grounds the few
// files that matter. Better to ground 6 files well than 60 badly.
func groundingContext(diff, root string) (string, int) {
	mods := localModules(diff)
	if len(mods) == 0 {
		return "", 0
	}

	var blocks []string
	found := 0
	for _, mod := range mods {
		if found >= maxGroundFiles {
			break
		}
		// Try the two obvious layouts: a module file or a package __init__.
		candidates := []string{
			filepath.Join(root, mod+".py"),
			filepath.Join(root, mod, "__init__.py"),
		}
		for _, path := range candidates {
			data, err := os.ReadFile(path)
			if err != nil {
				continue // not this layout; not a local module we can ground
			}
			src := string(data)
			if len(src) > maxGroundBytes {
				src = src[:maxGroundBytes] + "\n# …(truncated)…"
			}
			rel, _ := filepath.Rel(root, path)
			blocks = append(blocks, "### "+rel+"\n```python\n"+src+"\n```")
			found++
			break
		}
	}

	if found == 0 {
		return "", 0
	}
	return strings.Join(blocks, "\n\n"), found
}
