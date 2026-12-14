package provider

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptrace"
	"strconv"
	"sync/atomic"
	"time"
)

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type Request struct {
	Model       string    `json:"model"`
	Messages    []Message `json:"messages"`
	Temperature float64   `json:"temperature"`
	Max         int       `json:"max_tokens"`
	Stream      bool      `json:"stream"`
}

type Usage struct {
	Input  int64 `json:"prompt_tokens"`
	Output int64 `json:"completion_tokens"`
	Total  int64 `json:"total_tokens"`
}

type Choice struct {
	Index   int     `json:"index"`
	Message Message `json:"message"`
	Finish  string  `json:"finish_reason"`
}

type Result struct {
	Choices []Choice `json:"choices"`
	Usage   *Usage   `json:"usage,omitempty"`
}

type Failure struct {
	Status int
	Code   string
	Retry  bool
	After  time.Time
}

type HTTP struct {
	URL, Key, Kind string
	Client         *http.Client
}

func NewClient() *http.Client {
	return &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 64, MaxIdleConns: 192, IdleConnTimeout: time.Minute, MaxConnsPerHost: 256}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (h HTTP) Complete(ctx context.Context, q Request) (Result, *Failure) {
	var zero Result
	bad := &Failure{Status: 502, Code: "invalid_upstream"}
	url, payload := h.encode(q)
	var connected atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { connected.Store(true) }})
	r, e := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(payload))
	if e != nil {
		return zero, bad
	}
	r.GetBody = nil // Leave replay decisions to the router.
	r.Header.Set("Content-Type", "application/json")
	switch h.Kind {
	case "openai", "groq":
		r.Header.Set("Authorization", "Bearer "+h.Key)
	case "gemini":
		r.Header.Set("x-goog-api-key", h.Key)
	}
	resp, e := h.Client.Do(r)
	if e != nil {
		if ctx.Err() != nil {
			return zero, &Failure{Status: 504, Code: "timeout"}
		}
		return zero, &Failure{Status: 502, Code: "connection", Retry: !connected.Load()}
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 429, 502, 503, 504:
		code := "upstream_" + strconv.Itoa(resp.StatusCode)
		if resp.StatusCode == 429 {
			code = "upstream_throttled"
		}
		raw := resp.Header.Get("Retry-After")
		after, _ := http.ParseTime(raw)
		if n, err := strconv.ParseUint(raw, 10, 32); err == nil {
			after = time.Now().Add(time.Duration(n) * time.Second)
		}
		status := resp.StatusCode
		if status == 429 {
			status = 503
		}
		return zero, &Failure{Status: status, Code: code, Retry: true, After: after}
	case 200:
	default:
		return zero, bad
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, 1048577))
	if e != nil && len(b) > 0 {
		return zero, &Failure{Status: 502, Code: "partial_response"}
	}
	if e != nil || len(b) > 1048576 {
		return zero, bad
	}
	out, ok := decode(h.Kind, b)
	if !ok {
		return zero, bad
	}
	return out, nil
}
