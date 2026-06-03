// cleaner_llm_test.go: unit tests for the litellm cleaner.
//
// These use httptest to stand up a fake OpenAI-compatible server, so they run
// offline and don't touch the real endpoint. They verify both the request we
// send (model, messages, auth header, stream=false) and the failure contract
// the orchestrator depends on (errors on bad status / no choices / empty
// content / context timeout).
package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLLMCleaner_Success(t *testing.T) {
	var gotAuth, gotContentType string
	var gotReq chatRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotContentType = r.Header.Get("Content-Type")
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &gotReq)
		w.Header().Set("Content-Type", "application/json")
		// Note the surrounding whitespace and an extra reasoning_content field —
		// Clean must trim the former and ignore the latter.
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"  Hello, world.  ","reasoning_content":"thinking..."}}]}`)
	}))
	defer srv.Close()

	c := NewLLMCleaner(LLMConfig{
		Endpoint:     srv.URL + "/v1",
		Model:        "glm-4.7-flash",
		APIKey:       "sk-test",
		SystemPrompt: "fix grammar",
		Temperature:  0.2,
	}, srv.Client())

	out, err := c.Clean(context.Background(), "helo wrld")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out != "Hello, world." {
		t.Errorf("content = %q; want trimmed %q", out, "Hello, world.")
	}
	if gotAuth != "Bearer sk-test" {
		t.Errorf("Authorization = %q; want %q", gotAuth, "Bearer sk-test")
	}
	if gotContentType != "application/json" {
		t.Errorf("Content-Type = %q; want application/json", gotContentType)
	}
	if gotReq.Model != "glm-4.7-flash" {
		t.Errorf("model = %q; want glm-4.7-flash", gotReq.Model)
	}
	if gotReq.Stream {
		t.Error("stream = true; want false")
	}
	if len(gotReq.Messages) != 2 ||
		gotReq.Messages[0].Role != "system" || gotReq.Messages[0].Content != "fix grammar" ||
		gotReq.Messages[1].Role != "user" || gotReq.Messages[1].Content != "helo wrld" {
		t.Errorf("messages = %+v; want [system:'fix grammar', user:'helo wrld']", gotReq.Messages)
	}
}

func TestLLMCleaner_DisableReasoning(t *testing.T) {
	var rawBody string
	var gotReq chatRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		rawBody = string(b)
		_ = json.Unmarshal(b, &gotReq)
		io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer srv.Close()

	c := NewLLMCleaner(LLMConfig{Endpoint: srv.URL + "/v1", Model: "m", DisableReasoning: true}, srv.Client())
	if _, err := c.Clean(context.Background(), "x"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(rawBody, `"chat_template_kwargs"`) {
		t.Errorf("expected chat_template_kwargs in body; got %s", rawBody)
	}
	v, ok := gotReq.ChatTemplateKwargs["enable_thinking"]
	if !ok || v != false {
		t.Errorf("chat_template_kwargs.enable_thinking = %v (present=%v); want false", v, ok)
	}
}

func TestLLMCleaner_ReasoningOnByDefault(t *testing.T) {
	var rawBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		rawBody = string(b)
		io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer srv.Close()

	// DisableReasoning defaults to false (zero value) — the flag must be absent.
	c := NewLLMCleaner(LLMConfig{Endpoint: srv.URL + "/v1", Model: "m"}, srv.Client())
	if _, err := c.Clean(context.Background(), "x"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.Contains(rawBody, "chat_template_kwargs") {
		t.Errorf("did not expect chat_template_kwargs when DisableReasoning is false; got %s", rawBody)
	}
}

func TestLLMCleaner_NoAuthHeaderWhenKeyEmpty(t *testing.T) {
	var hadAuth bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, hadAuth = r.Header["Authorization"]
		io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer srv.Close()

	c := NewLLMCleaner(LLMConfig{Endpoint: srv.URL + "/v1", Model: "m"}, srv.Client())
	if _, err := c.Clean(context.Background(), "x"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if hadAuth {
		t.Error("Authorization header was sent despite empty APIKey")
	}
}

func TestLLMCleaner_HTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":"invalid api key"}`)
	}))
	defer srv.Close()

	c := NewLLMCleaner(LLMConfig{Endpoint: srv.URL + "/v1", Model: "m"}, srv.Client())
	if _, err := c.Clean(context.Background(), "x"); err == nil {
		t.Fatal("expected an error on HTTP 401, got nil")
	}
}

func TestLLMCleaner_NoChoices(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"choices":[]}`)
	}))
	defer srv.Close()

	c := NewLLMCleaner(LLMConfig{Endpoint: srv.URL + "/v1", Model: "m"}, srv.Client())
	if _, err := c.Clean(context.Background(), "x"); err == nil {
		t.Fatal("expected an error when response has no choices, got nil")
	}
}

func TestLLMCleaner_EmptyContent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Whitespace-only content must be treated as empty (and thus an error),
		// so the orchestrator never pastes a blank over the selection.
		io.WriteString(w, `{"choices":[{"message":{"content":"   \n  "}}]}`)
	}))
	defer srv.Close()

	c := NewLLMCleaner(LLMConfig{Endpoint: srv.URL + "/v1", Model: "m"}, srv.Client())
	if _, err := c.Clean(context.Background(), "x"); err == nil {
		t.Fatal("expected an error on empty/whitespace content, got nil")
	}
}

func TestLLMCleaner_ContextTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(150 * time.Millisecond) // outlast the context deadline below
		io.WriteString(w, `{"choices":[{"message":{"content":"too late"}}]}`)
	}))
	defer srv.Close()

	c := NewLLMCleaner(LLMConfig{Endpoint: srv.URL + "/v1", Model: "m"}, srv.Client())
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Millisecond)
	defer cancel()
	if _, err := c.Clean(ctx, "x"); err == nil {
		t.Fatal("expected an error when the context times out, got nil")
	}
}
