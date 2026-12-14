package gateway

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"

	"relay/internal/provider"
)

func TestGeminiEssay(t *testing.T) { testEssay(t, "gemini") }
func TestGroqEssay(t *testing.T)   { testEssay(t, "groq") }
func testEssay(t *testing.T, kind string) {
	alias := "essay-" + kind
	t.Setenv("RELAY_MODEL", alias)
	t.Setenv("GROQ_API_KEY", "fixture-key")
	t.Setenv("GEMINI_API_KEY", "fixture-key")
	t.Setenv("RELAY_API_KEY", key)
	g, err := Load("../../" + kind + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		b, _ := io.ReadAll(r.Body)
		if kind == "groq" {
			if r.URL.Path != "/openai/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer fixture-key" || !strings.Contains(string(b), `"model":"openai/gpt-oss-20b"`) {
				t.Error("invalid Groq request")
			}
		} else if r.URL.Path != "/v1beta/models/gemini-3.5-flash-lite:generateContent" || r.Header.Get("x-goog-api-key") != "fixture-key" || !strings.Contains(string(b), `"thinkingLevel":"MINIMAL"`) {
			t.Error("invalid Gemini request")
		}
		text := "Describe the change in street temperature."
		if strings.Contains(string(b), "systemInstruction") || strings.Contains(string(b), `"role":"system"`) {
			if !strings.Contains(string(b), "RUBRIC CONTEXT") || !strings.Contains(string(b), "reasoning") {
				t.Error("missing rubric or schema")
			}
			text = `{"grammar":{"score":8,"reasoning":"The sentence is grammatical."},"coherence":{"score":6,"reasoning":"The paragraph needs transitions."},"content":{"score":5,"reasoning":"There is little supporting detail."},"vocabulary":{"score":7,"reasoning":"The words are clear but simple."},"evidence":["Rain","cools the city"],"strengths":["Clear claim"],"weaknesses":["Few examples"],"suggestions":["Describe the change in street temperature."]}`
		}
		if kind == "groq" {
			json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]string{"role": "assistant", "content": text}}}})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"candidates": []any{map[string]any{"finishReason": "STOP", "content": map[string]any{"parts": []any{map[string]string{"text": text}}}}}, "usageMetadata": map[string]int{"promptTokenCount": 15, "candidatesTokenCount": 7}})
	}))
	defer upstream.Close()
	h := g.clients[kind].(provider.HTTP)
	if kind == "groq" {
		if h.URL != "https://api.groq.com/openai" {
			t.Fatal("unexpected Groq URL")
		}
		h.URL = upstream.URL + "/openai"
	} else {
		h.URL = upstream.URL
	}
	g.clients[kind] = h
	if os.Getenv("ESSAY_FIXTURE") == "1" {
		server := httptest.NewServer(g)
		defer server.Close()
		_, port, _ := net.SplitHostPort(server.Listener.Addr().String())
		t.Setenv("RELAY_PORT", port)
		t.Setenv("RELAY_HOST", "127.0.0.1")
		cmd := exec.CommandContext(t.Context(), "python", "/fixture/check_essay.py")
		output, e := cmd.CombinedOutput()
		if e != nil {
			t.Fatalf("%v %s", e, output)
		}
		t.Log(string(output))
	} else {
		w := request(t.Context(), g, key, strings.Replace(input, "feedback", alias, 1))
		if w.Code != 200 || w.Header().Get("X-Relay-Provider") != kind || w.Header().Get("X-Relay-Cache") != "BYPASS" {
			t.Fatal(w.Code)
		}
	}
	if calls.Load() != 1 {
		t.Fatal("unexpected attempt count")
	}
}
