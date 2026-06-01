package main

import "testing"

// These tests cover the two opinions that define glance: the confidence gate and
// blocker-aware nit suppression. They're pure functions over slices, no network,
// no git, so `go test` runs them in milliseconds and they're the part you'd walk
// an interviewer through.

func mk(sev Severity, conf float64) Finding {
	return Finding{File: "f.py", Line: 1, Severity: sev, Category: "c", Message: "m", Confidence: conf}
}

func TestConfidenceGateDropsLowConfidence(t *testing.T) {
	in := []Finding{
		mk(Concern, 0.9), // kept
		mk(Concern, 0.3), // dropped, below 0.6 floor
		mk(Nit, 0.59),    // dropped, just under
	}
	got := filterAndRank(in, 0.6)
	if len(got) != 1 {
		t.Fatalf("want 1 finding kept, got %d", len(got))
	}
	if got[0].Confidence != 0.9 {
		t.Fatalf("kept the wrong finding: %+v", got[0])
	}
}

func TestBlockerSuppressesNits(t *testing.T) {
	in := []Finding{
		mk(Nit, 0.95),
		mk(Blocker, 0.95),
		mk(Concern, 0.95),
	}
	got := filterAndRank(in, 0.6)
	// blocker present => nits dropped, leaving blocker + concern, blocker first.
	if len(got) != 2 {
		t.Fatalf("want 2 kept (nit suppressed), got %d", len(got))
	}
	if got[0].Severity != Blocker {
		t.Fatalf("want blocker ranked first, got %s", got[0].Severity)
	}
	for _, f := range got {
		if f.Severity == Nit {
			t.Fatal("a nit survived alongside a blocker")
		}
	}
}

func TestNitsKeptWhenNoBlocker(t *testing.T) {
	in := []Finding{mk(Nit, 0.95), mk(Concern, 0.95)}
	got := filterAndRank(in, 0.6)
	if len(got) != 2 {
		t.Fatalf("want both kept when no blocker, got %d", len(got))
	}
}

func TestHasBlocker(t *testing.T) {
	if hasBlocker([]Finding{mk(Concern, 0.9), mk(Nit, 0.9)}) {
		t.Fatal("reported a blocker where there is none")
	}
	if !hasBlocker([]Finding{mk(Blocker, 0.9)}) {
		t.Fatal("missed a real blocker")
	}
}

func TestImportExtraction(t *testing.T) {
	diff := "+++ b/x.py\n+import utils\n+from helpers.io import load\n+x = 1\n-import removed"
	got := localModules(diff)
	want := map[string]bool{"utils": true, "helpers": true}
	if len(got) != 2 {
		t.Fatalf("want 2 modules, got %d: %v", len(got), got)
	}
	for _, m := range got {
		if !want[m] {
			t.Fatalf("unexpected module %q", m)
		}
	}
}
