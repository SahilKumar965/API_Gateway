package provider

import (
	"encoding/json"
	"strings"
)

func (h HTTP) encode(q Request) (string, []byte) {
	url := h.URL
	var payload any = q
	switch h.Kind {
	case "openai", "groq":
		url += "/v1/chat/completions"
		body := map[string]any{"model": q.Model, "messages": q.Messages, "max_completion_tokens": q.Max, "temperature": q.Temperature}
		if h.Kind == "openai" {
			body["store"] = false
		} else {
			body["reasoning_effort"] = "low"
		}
		payload = body
	case "gemini":
		url += "/v1beta/models/" + q.Model + ":generateContent"
		thinking := map[string]any{"thinkingBudget": 0}
		if q.Model == "gemini-3.6-flash" || q.Model == "gemini-3.5-flash-lite" {
			thinking = map[string]any{"thinkingLevel": "MINIMAL"}
		}
		body := map[string]any{"generationConfig": map[string]any{
			"temperature":     q.Temperature,
			"maxOutputTokens": q.Max,
			"thinkingConfig":  thinking,
		}}
		var contents []any
		for _, m := range q.Messages {
			parts := []any{map[string]string{"text": m.Content}}
			if m.Role == "system" {
				body["systemInstruction"] = map[string]any{"parts": parts}
				continue
			}
			role := m.Role
			if role == "assistant" {
				role = "model"
			}
			contents = append(contents, map[string]any{"role": role, "parts": parts})
		}
		body["contents"] = contents
		payload = body
	}
	b, _ := json.Marshal(payload)
	return url, b
}

func usage(in, out, total *int64) *Usage {
	if in == nil || out == nil || *in < 0 || *out < 0 || *in > 1e9 || *out > 1e9 {
		return nil
	}
	n := *in + *out
	if total != nil {
		if *total < n {
			return nil
		}
		n = *total
	}
	return &Usage{*in, *out, n}
}

func decode(kind string, b []byte) (Result, bool) {
	var text, finish string
	var u *Usage
	if kind == "gemini" {
		var data struct {
			Candidates []struct {
				Content struct {
					Parts []struct {
						Text    string
						Thought bool
					}
				}
				FinishReason string
			}
			PromptFeedback struct{ BlockReason string }
			UsageMetadata  struct{ PromptTokenCount, CandidatesTokenCount, TotalTokenCount *int64 }
		}
		if json.Unmarshal(b, &data) != nil {
			return Result{}, false
		}
		m := data.UsageMetadata
		u = usage(m.PromptTokenCount, m.CandidatesTokenCount, m.TotalTokenCount)
		if data.PromptFeedback.BlockReason != "" {
			finish = "content_filter"
		} else if len(data.Candidates) == 1 {
			c := data.Candidates[0]
			var s strings.Builder
			for _, p := range c.Content.Parts {
				if !p.Thought {
					s.WriteString(p.Text)
				}
			}
			text = s.String()
			switch c.FinishReason {
			case "STOP":
				finish = "stop"
			case "MAX_TOKENS":
				finish = "length"
			case "SAFETY", "RECITATION", "BLOCKLIST", "PROHIBITED_CONTENT", "SPII":
				finish = "content_filter"
			}
		}
	} else {
		var data struct {
			Choices []struct {
				Message struct{ Role, Content, Refusal string }
				Finish  string `json:"finish_reason"`
			}
			Usage struct {
				In    *int64 `json:"prompt_tokens"`
				Out   *int64 `json:"completion_tokens"`
				Total *int64 `json:"total_tokens"`
			}
		}
		if json.Unmarshal(b, &data) != nil || len(data.Choices) != 1 {
			return Result{}, false
		}
		c := data.Choices[0]
		if c.Message.Role != "assistant" {
			return Result{}, false
		}
		u = usage(data.Usage.In, data.Usage.Out, data.Usage.Total)
		text = c.Message.Content
		finish = c.Finish
		if c.Message.Refusal != "" {
			finish = "content_filter"
		}
	}
	switch finish {
	case "content_filter":
		text = "Response withheld by provider."
	case "stop", "length":
		if strings.TrimSpace(text) == "" {
			return Result{}, false
		}
	default:
		return Result{}, false
	}
	return Result{[]Choice{{0, Message{"assistant", text}, finish}}, u}, true
}
