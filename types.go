package main

// All shared types live here, one place to look, like schemas.py in the repo
// this is descended from. Keeping them together is deliberate: when the LLM
// tool-schema and the render logic disagree, you want them visible side by side.

// Severity is the only axis the synthesizer-equivalent ranks on. Three buckets,
// no more, a reviewer that emits five severity levels just makes you do the
// triage it was supposed to do for you.
type Severity string

const (
	Blocker Severity = "blocker" // don't commit this
	Concern Severity = "concern" // worth a second look
	Nit     Severity = "nit"     // style / taste, never blocks
)

// Finding is one issue at one location. `Line` is the line number in the NEW
// version of the file (post-diff), so it maps to what you'd see in your editor.
//
// Confidence is the whole reason glance is quiet instead of noisy: the model
// self-scores 0..1, and anything below the threshold (see render.go) is dropped
// before you ever see it. A low-confidence finding is the model hedging, and a
// hedge you have to evaluate yourself costs the attention the tool was meant to
// save. So we don't show them.
type Finding struct {
	File       string   `json:"file"`
	Line       int      `json:"line"`
	Severity   Severity `json:"severity"`
	Category   string   `json:"category"`
	Message    string   `json:"message"`
	Suggestion string   `json:"suggestion"`
	Confidence float64  `json:"confidence"`
	// Why points at the local ground truth that justifies the finding, e.g.
	// "parse() takes 2 args per utils.py:14". Populated when --explain is on.
	// This is what turns "trust me" into "here's the evidence."
	Why string `json:"why"`
}

// findingsPayload is the exact shape we force the model to return via tool-use.
// The model can only *fill in this struct*, it can't free-type a review. That
// "select, don't invent" discipline is inherited from the parent project and
// is the integrity guarantee of the whole tool: every finding is structured,
// tied to a real line, and self-scored.
type findingsPayload struct {
	Findings []Finding `json:"findings"`
}

// config is the handful of knobs glance has. Read once at startup. No config
// file, no flags framework, a local tool you run on every commit should have
// roughly zero configuration surface.
type config struct {
	apiKey   string  // ANTHROPIC_API_KEY
	model    string  // GLANCE_MODEL, defaults below
	minConf  float64 // confidence floor; findings under this are dropped
	explain  bool    // --explain: include the `Why` evidence trail
	diffPath string  // optional file/path arg; empty => staged diff
	repoRoot string  // resolved once; grounding reads files relative to it
}

const (
	defaultModel   = "claude-haiku-4-5-20251001"
	defaultMinConf = 0.6 // tuned by gut, not science; edit to taste
	maxGroundFiles = 6   // cap local files we pull in, to keep the prompt bounded
	maxGroundBytes = 8000
)
