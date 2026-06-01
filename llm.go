package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// llm.go is the one network call glance makes. No SDK on purpose: the Anthropic
// Go SDK is heavier than we need, and under a tight line budget, one stdlib POST
// is more honest than pulling a dependency to hide three structs. It's also the
// only thing standing between "single static binary" and "binary + dep tree."

const anthropicURL = "https://api.anthropic.com/v1/messages"

// The system prompt is short on purpose. The grounding (ground.go) does the
// heavy lifting; the prompt's job is just to set the rules of the game.
const systemPrompt = `You are glance, a fast pre-commit code reviewer. You review a unified diff and return findings.

Rules:
- Only report concrete, defensible issues introduced by THIS diff. No generic advice.
- When local source files are provided as "ground truth", check the diff's calls/imports against them. If the diff calls a function that doesn't exist or with the wrong arguments per the ground truth, that's a blocker.
- Severity: "blocker" (bug / breakage / security), "concern" (likely problem), "nit" (style/taste).
- confidence is your own 0..1 estimate that the finding is real and worth surfacing. Be honest; low-confidence findings get dropped.
- line is the line number in the new version of the file.
- Do not invent issues. If the diff is clean, return an empty findings list.`

// the tool schema. Forcing tool_choice to this single tool is how we guarantee
// structured output: the model literally cannot reply with prose, only with a
// findingsPayload. That's the "select, don't invent" guarantee in code form.
func toolSchema(explain bool) map[string]any {
	props := map[string]any{
		"file":       map[string]any{"type": "string"},
		"line":       map[string]any{"type": "integer"},
		"severity":   map[string]any{"type": "string", "enum": []string{"blocker", "concern", "nit"}},
		"category":   map[string]any{"type": "string"},
		"message":    map[string]any{"type": "string"},
		"suggestion": map[string]any{"type": "string"},
		"confidence": map[string]any{"type": "number"},
	}
	required := []string{"file", "line", "severity", "category", "message", "suggestion", "confidence"}
	if explain {
		props["why"] = map[string]any{"type": "string", "description": "the ground-truth evidence for this finding, e.g. 'parse() takes 2 args per utils.py:14'"}
		required = append(required, "why")
	}
	return map[string]any{
		"name":        "submit_findings",
		"description": "Submit the structured list of review findings.",
		"input_schema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"findings": map[string]any{
					"type":  "array",
					"items": map[string]any{"type": "object", "properties": props, "required": required},
				},
			},
			"required": []string{"findings"},
		},
	}
}

// review sends the diff + grounding to the model and returns the structured
// findings. One call, one shot, no retries, no streaming. If it fails, it fails
// loudly; a pre-commit tool that silently half-works is worse than one that errors.
func review(cfg config, userMessage string) (findingsPayload, error) {
	body := map[string]any{
		"model":       cfg.model,
		"max_tokens":  4096,
		"system":      systemPrompt,
		"messages":    []map[string]any{{"role": "user", "content": userMessage}},
		"tools":       []any{toolSchema(cfg.explain)},
		"tool_choice": map[string]any{"type": "tool", "name": "submit_findings"},
	}
	raw, _ := json.Marshal(body)

	req, err := http.NewRequest("POST", anthropicURL, bytes.NewReader(raw))
	if err != nil {
		return findingsPayload{}, err
	}
	req.Header.Set("x-api-key", cfg.apiKey)
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("content-type", "application/json")

	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return findingsPayload{}, fmt.Errorf("anthropic request failed: %w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return findingsPayload{}, fmt.Errorf("anthropic returned %d: %s", resp.StatusCode, string(data))
	}

	// We only need the content blocks; find the tool_use block and decode its
	// input straight into our payload. Extracting by block *type* (not position)
	// is deliberate, the API may prepend a text block before the tool_use.
	var parsed struct {
		Content []struct {
			Type  string          `json:"type"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		} `json:"content"`
		StopReason string `json:"stop_reason"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return findingsPayload{}, fmt.Errorf("could not parse anthropic response: %w", err)
	}
	for _, block := range parsed.Content {
		if block.Type == "tool_use" && block.Name == "submit_findings" {
			var out findingsPayload
			if err := json.Unmarshal(block.Input, &out); err != nil {
				return findingsPayload{}, fmt.Errorf("could not decode findings: %w", err)
			}
			return out, nil
		}
	}
	return findingsPayload{}, fmt.Errorf("no submit_findings tool_use block (stop_reason=%q)", parsed.StopReason)
}
