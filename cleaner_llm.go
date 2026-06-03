// cleaner_llm.go: the v1 Cleaner — a local LLM reached through litellm's
// OpenAI-compatible HTTP API (POST {endpoint}/chat/completions).
//
// Why a tiny hand-rolled HTTP client instead of an LLM SDK: litellm already
// fronts the user's models behind the standard OpenAI "chat completions" wire
// format, so all we need is to POST a small JSON body and read one field back.
// No SDK, no extra dependencies, and the model is swappable purely by changing
// a config string — which is exactly what the charter asked for.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// LLMConfig holds everything the LLM cleaner needs to reach litellm. It is a
// plain value type (deliberately NOT the global Config) so the cleaner stays
// self-contained and unit-testable in isolation; main builds one of these from
// the user's Config at startup (wired up in a later sub-step).
type LLMConfig struct {
	// Endpoint is the OpenAI-compatible base URL, including the /v1 segment,
	// e.g. "https://lite.schmitzplex.com/v1". Clean() appends "/chat/completions".
	Endpoint string
	// Model is the public model name the proxy advertises, e.g. "glm-4.7-flash"
	// (NOT litellm's internal "openai/glm-4.7-flash" routing name).
	Model string
	// APIKey is the litellm bearer token. If empty, no Authorization header is
	// sent (useful for unauthenticated local endpoints and tests).
	APIKey string
	// SystemPrompt is the cleanup instruction sent as the system message.
	SystemPrompt string
	// Temperature controls randomness. Grammar fixing wants low/deterministic
	// output, so callers should pass something small (e.g. 0.2).
	Temperature float64
	// DisableReasoning, when true, asks the model to skip its "thinking" pass
	// by sending chat_template_kwargs.enable_thinking=false in the request.
	// For grammar fixing the reasoning is pure latency — measured ~7.6s -> ~1.4s
	// on glm-4.7-flash with it off (and ~530 -> ~19 completion tokens) — so the
	// config wiring defaults this on. It's harmless on servers/models that don't
	// recognize the flag: unknown chat_template_kwargs are ignored.
	DisableReasoning bool
}

// LLMCleaner implements Cleaner against an OpenAI-compatible chat endpoint.
type LLMCleaner struct {
	cfg    LLMConfig
	client *http.Client
}

// NewLLMCleaner builds an LLMCleaner. Pass a custom *http.Client to control
// timeouts/transport (and to inject a test server's client); nil falls back to
// http.DefaultClient. Note: per-request deadlines come from the context passed
// to Clean, so a client without its own Timeout is fine.
func NewLLMCleaner(cfg LLMConfig, client *http.Client) *LLMCleaner {
	if client == nil {
		client = http.DefaultClient
	}
	return &LLMCleaner{cfg: cfg, client: client}
}

// The request/response structs below mirror only the slice of the OpenAI
// chat-completions schema we actually use. Fields we don't need (usage,
// timings, and the model's reasoning_content) are simply not declared, so
// encoding/json ignores them on the way in.
type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Temperature float64       `json:"temperature"`
	Stream      bool          `json:"stream"`
	// ChatTemplateKwargs carries vLLM/SGLang chat-template options such as
	// {"enable_thinking": false}. omitempty keeps it out of the JSON entirely
	// when unused, so the request is byte-for-byte unchanged for servers that
	// don't expect this extension.
	ChatTemplateKwargs map[string]any `json:"chat_template_kwargs,omitempty"`
}

type chatResponse struct {
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
}

// Clean sends text to the LLM and returns the cleaned result. See the Cleaner
// interface for the failure contract this method upholds.
func (c *LLMCleaner) Clean(ctx context.Context, text string) (string, error) {
	reqBody := chatRequest{
		Model: c.cfg.Model,
		Messages: []chatMessage{
			{Role: "system", Content: c.cfg.SystemPrompt},
			{Role: "user", Content: text},
		},
		Temperature: c.cfg.Temperature,
		Stream:      false, // we want the whole reply at once, not a token stream
	}
	if c.cfg.DisableReasoning {
		reqBody.ChatTemplateKwargs = map[string]any{"enable_thinking": false}
	}
	buf, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("cleaner: marshal request: %w", err)
	}

	// TrimRight tolerates a trailing slash in the configured endpoint so both
	// ".../v1" and ".../v1/" produce the same URL.
	url := strings.TrimRight(c.cfg.Endpoint, "/") + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(buf))
	if err != nil {
		return "", fmt.Errorf("cleaner: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		// Covers network failures AND context timeout/cancel.
		return "", fmt.Errorf("cleaner: request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("cleaner: read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		// Include a short snippet of the body so the debug log can show *why*
		// (e.g. a litellm auth or model-name error) without dumping everything.
		snippet := strings.TrimSpace(string(body))
		if len(snippet) > 200 {
			snippet = snippet[:200] + "…"
		}
		return "", fmt.Errorf("cleaner: endpoint returned HTTP %d: %s", resp.StatusCode, snippet)
	}

	var parsed chatResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", fmt.Errorf("cleaner: parse response: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return "", fmt.Errorf("cleaner: response contained no choices")
	}
	// Trim surrounding whitespace/newlines the model may add around the text.
	cleaned := strings.TrimSpace(parsed.Choices[0].Message.Content)
	if cleaned == "" {
		// Empty-with-nil-error is forbidden by the Cleaner contract: pasting an
		// empty string would wipe the user's selection. Treat it as a failure.
		return "", fmt.Errorf("cleaner: model returned empty content")
	}
	return cleaned, nil
}
