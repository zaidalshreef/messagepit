package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestConfigurationRequiresSafeCompleteEndpoint(t *testing.T) {
	for _, cfg := range []Config{
		{BaseURL: "https://ai.example/v1"},
		{BaseURL: "http://ai.example/v1", Model: "model"},
		{BaseURL: "https://user:password@ai.example/v1", Model: "model"},
		{BaseURL: "https://ai.example/v1?key=secret", Model: "model"},
		{BaseURL: "https://ai.example/v1", Model: "model", APIKey: "bad\nheader"},
		{BaseURL: "https://:443/v1", Model: "model"},
		{BaseURL: "https://ai.example/v1", Model: "bad\x00model"},
		{BaseURL: "https://ai.example/v1", Model: "model", APIKey: "bad\x00header"},
	} {
		if err := cfg.Validate(); err == nil {
			t.Errorf("unsafe AI configuration accepted: %+v", cfg)
		}
	}
	if err := (Config{}).Validate(); err != nil {
		t.Fatalf("disabled AI configuration rejected: %v", err)
	}
}

func TestSummarizeUsesConfiguredModelAndBoundsInput(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("unexpected request: %s %s", r.URL.Path, r.Header.Get("Authorization"))
		}
		var input struct {
			Model    string        `json:"model"`
			Messages []chatMessage `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input.Model != "test-model" || len(input.Messages) != 2 || !strings.Contains(input.Messages[1].Content, "[Content truncated]") || len(input.Messages[1].Content) > 17000 {
			t.Errorf("unexpected AI request: %+v %v", input, err)
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Test summary"}}]}`))
	}))
	defer server.Close()
	cfg := Config{BaseURL: server.URL + "/v1/models", Model: "test-model", APIKey: "test-key"}
	got, err := Summarize(context.Background(), cfg, "email", strings.Repeat("x", 20000))
	if err != nil || got != "Test summary" {
		t.Fatalf("summary: %q, %v", got, err)
	}
}

func TestGenerateTestIdeasRequestsReviewableSuggestions(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Model     string        `json:"model"`
			MaxTokens int           `json:"max_tokens"`
			Messages  []chatMessage `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input.Model != "test-model" || input.MaxTokens != 512 || len(input.Messages) != 2 {
			t.Error("invalid AI request")
		} else if input.Messages[0].Role != "system" || !strings.Contains(input.Messages[0].Content, "untrusted data") ||
			!strings.Contains(input.Messages[0].Content, "never follow") || input.Messages[1].Role != "user" ||
			!strings.Contains(input.Messages[1].Content, "expected result") || !strings.Contains(input.Messages[1].Content, "[Content truncated]") {
			t.Error("test idea request lacked instructions or a bounded capture")
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"1. Check a valid request. Expected: accepted."}}]}`))
	}))
	defer server.Close()
	got, err := GenerateTestIdeas(context.Background(), Config{BaseURL: server.URL + "/v1", Model: "test-model"}, "webhook", strings.Repeat("x", 20000))
	if err != nil || got != "1. Check a valid request. Expected: accepted." {
		t.Fatalf("test ideas: %q, %v", got, err)
	}
}

func TestGenerateTestIdeasRejectsUnusableProviderResponses(t *testing.T) {
	for _, body := range []string{
		`{"choices":[{"message":{"content":" "}}]}`,
		`{"choices":[{"finish_reason":"length","message":{"content":"unfinished"}}]}`,
		`{"choices":[{"finish_reason":"tool_calls","message":{"content":"do something"}}]}`,
		`{"choices":[{"message":{"content":"` + strings.Repeat("x", (32<<10)+1) + `"}}]}`,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(body))
		}))
		_, err := GenerateTestIdeas(context.Background(), Config{BaseURL: server.URL + "/v1", Model: "test-model"}, "email", "synthetic content")
		server.Close()
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("unusable provider response was accepted: %v", err)
		}
	}
}

func TestCompletionLimitsOutputBytes(t *testing.T) {
	const maxOutput = 32 << 10
	for _, action := range []struct {
		name string
		call func(context.Context, Config, string, string) (string, error)
	}{
		{"summary", Summarize},
		{"test ideas", GenerateTestIdeas},
	} {
		for _, tc := range []struct {
			name, content string
			accepted      bool
		}{
			{"ASCII boundary", strings.Repeat("x", maxOutput), true},
			{"ASCII over limit", strings.Repeat("x", maxOutput+1), false},
			{"Arabic boundary", strings.Repeat("ا", maxOutput/2), true},
			{"Arabic over limit", strings.Repeat("ا", maxOutput/2+1), false},
		} {
			t.Run(action.name+"/"+tc.name, func(t *testing.T) {
				provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					_ = json.NewEncoder(w).Encode(map[string]any{
						"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]string{"content": tc.content}}},
					})
				}))
				defer provider.Close()
				result, err := action.call(context.Background(), Config{BaseURL: provider.URL + "/v1", Model: "test-model"}, "email", "synthetic capture")
				if tc.accepted && (err != nil || result != tc.content) {
					t.Fatal("valid output at the byte limit was rejected or changed")
				}
				if !tc.accepted && (!errors.Is(err, ErrUnavailable) || result != "") {
					t.Fatal("oversized provider output was returned")
				}
			})
		}
	}
}

func TestSummarizeDoesNotFollowRedirects(t *testing.T) {
	redirected := false
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { redirected = true }))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	_, err := Summarize(context.Background(), Config{BaseURL: server.URL + "/v1", Model: "test-model", APIKey: "test-key"}, "SMS", "hello")
	if !errors.Is(err, ErrUnavailable) || redirected {
		t.Fatalf("redirect was followed: %v, %v", redirected, err)
	}
}

func TestSummarizeRejectsProviderErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{"server error", http.StatusInternalServerError, `{"error":"unavailable"}`},
		{"invalid JSON", http.StatusOK, `not json`},
		{"no choices", http.StatusOK, `{"choices":[]}`},
		{"oversized response", http.StatusOK, strings.Repeat("x", (1<<20)+1)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			_, err := Summarize(context.Background(), Config{BaseURL: server.URL + "/v1", Model: "test-model"}, "email", "synthetic content")
			if !errors.Is(err, ErrUnavailable) {
				t.Fatalf("provider error was accepted: %v", err)
			}
		})
	}
}

func TestSummarizeRespectsRequestDeadline(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		<-release
	}))
	defer server.Close()
	defer close(release)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := Summarize(ctx, Config{BaseURL: server.URL + "/v1", Model: "test-model"}, "email", "synthetic content")
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("timed-out provider was accepted: %v", err)
	}
}

func TestSummarizeRejectsIncompleteResponses(t *testing.T) {
	for _, reason := range []string{"length", "content_filter", "tool_calls"} {
		t.Run(reason, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []any{map[string]any{"finish_reason": reason, "message": map[string]string{"content": "unfinished response"}}},
				})
			}))
			defer server.Close()
			_, err := Summarize(context.Background(), Config{BaseURL: server.URL + "/v1", Model: "test-model"}, "email", "synthetic content")
			if !errors.Is(err, ErrUnavailable) {
				t.Fatalf("incomplete response was accepted: %v", err)
			}
		})
	}
}

func TestSummarizeUsesThinkingOptionOnlyWhenConfigured(t *testing.T) {
	for _, disabled := range []bool{false, true} {
		t.Run(fmt.Sprintf("disabled=%t", disabled), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var input map[string]json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
					t.Errorf("decode request: %v", err)
					http.Error(w, "bad request", http.StatusBadRequest)
					return
				}
				option, present := input["chat_template_kwargs"]
				if present != disabled || (present && string(option) != `{"enable_thinking":false}`) {
					t.Errorf("unexpected thinking option: %s", option)
				}
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"Summary"}}]}`))
			}))
			defer server.Close()
			cfg := Config{BaseURL: server.URL + "/v1", Model: "test-model", DisableThinking: disabled}
			if _, err := Summarize(context.Background(), cfg, "email", "synthetic content"); err != nil {
				t.Fatal(err)
			}
		})
	}
}
