package provider

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLiveFixtures(t *testing.T) {
	for _, c := range []struct{ kind, path, header, value, limit, role, ok, blocked string }{
		{"openai", "/v1/chat/completions", "Authorization", "Bearer secret", `"max_completion_tokens":77`, `"role":"assistant"`, `{"choices":[{"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":2,"completion_tokens":1}}`, `{"choices":[{"message":{"role":"assistant","refusal":"no"},"finish_reason":"stop"}]}`},
		{"groq", "/openai/v1/chat/completions", "Authorization", "Bearer secret", `"max_completion_tokens":77`, `"role":"assistant"`, `{"choices":[{"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":2,"completion_tokens":1}}`, `{"choices":[{"message":{"role":"assistant","refusal":"no"},"finish_reason":"stop"}]}`},
		{"gemini", "/v1beta/models/test:generateContent", "x-goog-api-key", "secret", `"maxOutputTokens":77`, `"role":"model"`, `{"candidates":[{"content":{"parts":[{"text":"hi"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":2,"candidatesTokenCount":1}}`, `{"promptFeedback":{"blockReason":"SAFETY"}}`},
	} {
		for _, body := range []string{c.ok, c.blocked, "error"} {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				if r.URL.RequestURI() != c.path || r.Header.Get(c.header) != c.value || !strings.Contains(string(b), c.limit) || !strings.Contains(string(b), c.role) || !strings.Contains(string(b), "system") {
					t.Error(c.kind, string(b))
				}
				if c.kind == "groq" && (strings.Contains(string(b), `"store"`) || !strings.Contains(string(b), `"reasoning_effort":"low"`)) {
					t.Error("wrong Groq parameters")
				}
				if body == "error" {
					w.WriteHeader(429)
					return
				}
				io.WriteString(w, body)
			}))
			h := HTTP{s.URL, "secret", c.kind, NewClient()}
			if c.kind == "groq" {
				h.URL += "/openai"
			}
			out, f := h.Complete(t.Context(), Request{Model: "test", Messages: []Message{{"system", "rules"}, {"user", "hi"}, {"assistant", "ok"}, {"user", "go"}}, Max: 77})
			s.Close()
			switch body {
			case "error":
				if f == nil || !f.Retry || f.Code != "upstream_throttled" {
					t.Fatal(f)
				}
			case c.ok:
				if f != nil || out.Usage == nil || out.Usage.Total != 3 || out.Choices[0].Message.Content != "hi" {
					t.Fatal(out)
				}
			default:
				if f != nil || out.Usage != nil || out.Choices[0].Finish != "content_filter" {
					t.Fatal(out)
				}
			}
		}
	}
}
