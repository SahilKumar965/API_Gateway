package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"relay/internal/provider"
)

const key = "tenant-secret-sentinel-123456789123456789"
const input = `{"model":"feedback","messages":[{"role":"user","content":"essay-sentinel"}],"temperature":0}`
const success = `{"choices":[{"message":{"role":"assistant","content":"output-sentinel"},"finish_reason":"stop"}]}`

func setup(t *testing.T) *Gateway {
	t.Helper()
	t.Setenv("RELAY_API_KEY", key)
	t.Setenv("SECOND_KEY", key+"2")
	g, e := Load("../../mock.json")
	if e != nil {
		t.Fatal(e)
	}
	return g
}

func request(ctx context.Context, g *Gateway, k, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(ctx, "POST", "/v1/chat/completions", strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+k)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Relay-Cache-Mode", "allow")
	w := httptest.NewRecorder()
	g.ServeHTTP(w, r)
	return w
}

func fixture(t *testing.T, g *Gateway, name string, h http.HandlerFunc) {
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	g.clients[name] = provider.HTTP{URL: s.URL, Client: provider.NewClient()}
}

func TestRouting(t *testing.T) {
	for _, c := range []struct {
		name, k, body      string
		status, want, a, b int
	}{
		{"primary", key, input, 200, 200, 1, 0}, {"fallback", key, input, 503, 200, 1, 1}, {"throttle", key, input, 429, 200, 1, 1}, {"blocked", key + "2", input, 503, 503, 1, 0}, {"auth", "wrong", input, 200, 401, 0, 0}, {"stream", key, strings.Replace(input, "0}", "0,\"stream\":true}", 1), 200, 400, 0, 0}, {"extra", key, input + "{}", 200, 400, 0, 0}, {"malformed", key, input, 201, 502, 1, 0}, {"denied", key, input, 401, 502, 1, 0}, {"large", key, strings.Repeat(" ", 262145), 200, 413, 0, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := setup(t)
			var a, b atomic.Int32
			fixture(t, g, "primary", func(w http.ResponseWriter, r *http.Request) {
				a.Add(1)
				if c.status == 201 {
					io.WriteString(w, "{")
					return
				}
				w.WriteHeader(c.status)
				io.WriteString(w, success)
			})
			fixture(t, g, "backup", func(w http.ResponseWriter, r *http.Request) { b.Add(1); io.WriteString(w, success) })
			w := request(t.Context(), g, c.k, c.body)
			if w.Code != c.want || int(a.Load()) != c.a || int(b.Load()) != c.b {
				t.Fatalf("%d %d %d", w.Code, a.Load(), b.Load())
			}
		})
	}
}

func TestCancellation(t *testing.T) {
	for _, deadline := range []bool{false, true} {
		g := setup(t)
		g.slots["primary"] = make(chan struct{}, 1)
		started, done := make(chan struct{}), make(chan struct{})
		fixture(t, g, "primary", func(w http.ResponseWriter, r *http.Request) {
			io.Copy(io.Discard, r.Body)
			close(started)
			<-r.Context().Done()
			close(done)
		})
		fixture(t, g, "backup", func(w http.ResponseWriter, r *http.Request) { t.Error("replayed") })
		ctx, cancel := context.WithCancel(t.Context())
		if deadline {
			g.AttemptMS = 150
		}
		result := make(chan int, 1)
		go func() { result <- request(ctx, g, key, input).Code }()
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("no request")
		}
		if request(ctx, g, key, input).Code != 503 {
			t.Error("capacity")
		}
		if !deadline {
			cancel()
		}
		if <-result != 504 {
			t.Error("timeout")
		}
		cancel()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("upstream still active")
		}
		if len(g.global)+len(g.slots["primary"]) != 0 {
			t.Error("permit leak")
		}
	}
}

func FuzzParse(f *testing.F) {
	f.Add(input)
	f.Add("null")
	f.Fuzz(func(t *testing.T, s string) {
		q, ok := parse(strings.NewReader(s))
		if ok && q.Messages[len(q.Messages)-1].Role != "user" {
			t.Fatal("role")
		}
	})
}

func TestOperator(t *testing.T) {
	g := setup(t)
	op, e := g.Operator(key + "op")
	if e != nil {
		t.Fatal(e)
	}
	for _, path := range []string{"/admin", "/metrics", "/admin/api/usage"} {
		for i, h := range []http.Handler{g, op, op} {
			r := httptest.NewRequest("GET", path, nil)
			if i == 2 {
				r.SetBasicAuth("operator", key+"op")
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if i == 1 && path == "/admin" && (w.Header().Get("WWW-Authenticate") == "" || !strings.Contains(w.Body.String(), "OPERATOR_KEY") || strings.Contains(w.Body.String(), key)) {
				t.Fatal("missing challenge or unsafe login guidance")
			}
			if w.Code != []int{404, 401, 200}[i] {
				t.Errorf("%s %d", path, w.Code)
			}
		}
	}
}

func TestValidation(t *testing.T) {
	g := setup(t)
	fixture(t, g, "primary", func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected upstream request") })
	for _, extra := range []string{`"url":"x"`, `"stream":null`, `"temperature":0`, `"max_tokens":2049`, `"TENANT":"x"`, `"stream":true`} {
		body := strings.TrimSuffix(input, "}") + "," + extra + "}"
		if request(t.Context(), g, key, body).Code != 400 {
			t.Errorf("accepted %s", extra)
		}
	}
	for _, messages := range []string{`[]`, `[{"role":"assistant","content":"a"}]`, `[{"role":"system","content":"a"}]`, `[{"role":"user","content":" "}]`, `[{"role":"user","content":"a"},{"role":"user","content":"b"}]`} {
		if request(t.Context(), g, key, `{"model":"feedback","messages":`+messages+"}").Code != 400 {
			t.Error(messages)
		}
	}
	if request(t.Context(), g, key, strings.Replace(input, "feedback", "unknown", 1)).Code != 403 {
		t.Error("alias")
	}
	r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(input))
	r.Header.Set("Authorization", "Bearer "+key)
	w := httptest.NewRecorder()
	g.ServeHTTP(w, r)
	if w.Code != 415 {
		t.Error(w.Code)
	}
}

func TestCooldownAndPermission(t *testing.T) {
	g := setup(t)
	var calls atomic.Int32
	fixture(t, g, "primary", func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(429)
	})
	fixture(t, g, "backup", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, success) })
	route := g.routes["feedback"]
	route.Fallback = false
	g.routes["feedback"] = route
	if request(t.Context(), g, key, input).Code != 503 {
		t.Fatal("route permission")
	}
	route.Fallback = true
	g.routes["feedback"] = route
	w := request(t.Context(), g, key, input)
	if calls.Load() != 1 || w.Header().Get("X-Relay-Fallback") != "true" || w.Code != 200 {
		t.Fatal("retry-after ignored")
	}
}
