package gateway

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"relay/internal/provider"
	"relay/internal/store"
)

func id() string         { return fmt.Sprintf("%x", makeRandom()) }
func makeRandom() []byte { b := make([]byte, 16); rand.Read(b); return b }
func parse(r io.Reader) (provider.Request, bool) {
	q := provider.Request{Temperature: .7, Max: 256}
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	if d.Decode(&q) != nil || d.Decode(new(any)) != io.EOF || q.Stream {
		return q, false
	}
	if q.Max < 1 || q.Max > 2048 || q.Temperature < 0 || q.Temperature > 1 {
		return q, false
	}
	if len(q.Messages) < 1 || len(q.Messages) > 32 {
		return q, false
	}
	role := "user"
	for i, m := range q.Messages {
		if strings.TrimSpace(m.Content) == "" {
			return q, false
		}
		if i == 0 && m.Role == "system" {
			continue
		}
		if m.Role != role {
			return q, false
		}
		if role == "user" {
			role = "assistant"
		} else {
			role = "user"
		}
	}
	return q, role == "assistant"
}

func (g *Gateway) call(ctx context.Context, t Target, q provider.Request) (provider.Result, *provider.Failure) {
	g.mu.Lock()
	until := g.cooldown[t]
	g.mu.Unlock()
	if time.Now().Before(until) {
		return provider.Result{}, &provider.Failure{Status: 503, Code: "cooldown", Retry: true}
	}
	busy := &provider.Failure{Status: 503, Code: "capacity"}
	select {
	case g.global <- struct{}{}:
		defer func() { <-g.global }()
	default:
		return provider.Result{}, busy
	}
	s := g.slots[t.Provider]
	select {
	case s <- struct{}{}:
		defer func() { <-s }()
	default:
		return provider.Result{}, busy
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(g.AttemptMS)*time.Millisecond)
	defer cancel()
	q.Model = t.Model
	result, f := g.clients[t.Provider].Complete(ctx, q)
	if f != nil && !f.After.IsZero() {
		g.mu.Lock()
		if g.cooldown[t].Before(f.After) {
			g.cooldown[t] = f.After
		}
		g.mu.Unlock()
	}
	if f != nil && f.Code == "partial_response" {
		return provider.Result{}, f
	}
	if ctx.Err() != nil {
		return provider.Result{}, &provider.Failure{Status: 504, Code: "timeout"}
	}
	return result, f
}

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rid := "req_" + id()
	h := w.Header()
	h.Set("X-Request-ID", rid)
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	send := func(status int, x any) { w.WriteHeader(status); json.NewEncoder(w).Encode(x) }
	fail := func(status int, code string) {
		send(status, map[string]any{"error": map[string]string{"code": code, "message": http.StatusText(status), "request_id": rid}})
	}
	if r.Method == "GET" && (r.URL.Path == "/healthz" || r.URL.Path == "/readyz") {
		if r.URL.Path == "/readyz" {
			ctx, cancel := context.WithTimeout(r.Context(), 250*time.Millisecond)
			defer cancel()
			if g.Limits.Ready(ctx) != nil {
				fail(503, "dependency")
				return
			}
		}
		send(200, true)
		return
	}
	if r.URL.Path != "/v1" && !strings.HasPrefix(r.URL.Path, "/v1/") {
		fail(404, "not_found")
		return
	}
	key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	tenant, found := g.keys[sha256.Sum256([]byte(key))]
	if !ok || !found || len(r.Header.Values("Authorization")) != 1 {
		fail(401, "unauthorized")
		return
	}
	if r.Method == "GET" && r.URL.Path == "/v1/models" {
		send(200, map[string]any{"models": tenant.Aliases})
		return
	}
	if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" {
		fail(404, "not_found")
		return
	}
	if typ, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); typ != "application/json" {
		fail(415, "json_required")
		return
	}
	body, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 256<<10))
	if e != nil {
		var limit *http.MaxBytesError
		if errors.As(e, &limit) {
			fail(413, "too_large")
		} else {
			fail(400, "bad_request")
		}
		return
	}
	if !utf8.Valid(body) || !strictJSON(body) {
		fail(400, "bad_request")
		return
	}
	q, ok := parse(bytes.NewReader(body))
	if !ok || q.Model == "" {
		fail(400, "bad_request")
		return
	}
	if !slices.Contains(tenant.Aliases, q.Model) {
		fail(403, "forbidden")
		return
	}
	route := g.routes[q.Model]
	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(g.OverallMS)*time.Millisecond)
	defer cancel()
	rec := store.Record{ID: rid, Tenant: tenant.ID, Alias: q.Model, Revision: route.Revision, At: time.Now(), Cache: "BYPASS", Status: 200}
	defer func() { rec.MS = time.Since(rec.At).Milliseconds(); g.record(ctx, rec) }()
	reject := func(status int, code string) { rec.Status = status; rec.Error = code; fail(status, code) }
	retry, err := g.Limits.Allow(ctx, tenant.ID, g.Burst, g.Rate)
	if err != nil {
		reject(503, "dependency")
		return
	}
	if retry > 0 {
		h.Set("Retry-After", fmt.Sprint(retry))
		reject(429, "rate_limited")
		return
	}
	success := func(out provider.Result) {
		h.Set("X-Relay-Provider", rec.Provider)
		h.Set("X-Relay-Fallback", fmt.Sprint(rec.Fallback != ""))
		h.Set("X-Relay-Cache", rec.Cache)
		send(200, struct {
			ID      string `json:"id"`
			Object  string `json:"object"`
			Created int64  `json:"created"`
			Model   string `json:"model"`
			provider.Result
		}{"chatcmpl_" + id(), "chat.completion", time.Now().Unix(), q.Model, out})
	}
	var cacheKey string
	if tenant.Cache && q.Temperature == 0 && r.Header.Get("X-Relay-Cache-Mode") == "allow" && len(r.Header.Values("X-Relay-Cache-Mode")) == 1 {
		cacheKey = g.cacheKey(tenant, route, q)
		if cached, ok, err := g.Limits.Get(ctx, cacheKey); err == nil {
			if ok {
				rec.Provider = route.Targets[0].Provider
				rec.Cache = "HIT"
				success(cached)
				return
			}
			rec.Cache = "MISS"
		}
	}
	out, f := g.route(ctx, tenant, route, q, &rec)
	if f != nil {
		reject(f.Status, f.Code)
		return
	}
	if rec.Cache == "MISS" && g.Limits.Put(ctx, cacheKey, out, time.Duration(g.TTL)*time.Second) != nil {
		rec.Cache = "BYPASS"
	}
	success(out)
}

// route dispatches sequentially. A second destination must pass both permission checks.
func (g *Gateway) route(ctx context.Context, tenant Tenant, route Route, q provider.Request, rec *store.Record) (provider.Result, *provider.Failure) {
	var out provider.Result
	var f *provider.Failure
	for i, t := range route.Targets {
		if i >= g.Attempts || ctx.Err() != nil {
			break
		}
		if i > 0 {
			canReplay := f.Retry || (f.Code == "timeout" && route.ReplayTimeout)
			if !route.Fallback || !tenant.Fallback || !canReplay {
				break
			}
			rec.Fallback = f.Code
		}
		start := time.Now()
		out, f = g.call(ctx, t, q)
		rec.Provider = t.Provider
		a := store.Attempt{Provider: t.Provider, Model: t.Model, MS: time.Since(start).Milliseconds()}
		if f != nil {
			a.Outcome = f.Code
		} else {
			a.Outcome = out.Choices[0].Finish
			if u := out.Usage; u != nil {
				a.Input = &u.Input
				a.Output = &u.Output
				a.Cost = g.Prices[t.Provider+"/"+t.Model].cost(u)
			}
		}
		if f == nil || f.Code != "capacity" && f.Code != "cooldown" {
			rec.Attempts = append(rec.Attempts, a)
		}
		if i > 0 || f != nil || a.Outcome != "stop" {
			rec.Cache = "BYPASS"
		}
		if f == nil {
			return out, nil
		}
	}
	if ctx.Err() != nil {
		return provider.Result{}, &provider.Failure{Status: 504, Code: "timeout"}
	}
	return provider.Result{}, f
}

// encoding/json otherwise accepts repeated fields, nulls and case variants.
func strictJSON(b []byte) bool {
	d := json.NewDecoder(bytes.NewReader(b))
	var value func(int) bool
	value = func(depth int) bool {
		if depth > 4 {
			return false
		}
		tok, err := d.Token()
		if err != nil || tok == nil {
			return false
		}
		switch tok {
		case json.Delim('{'):
			seen := map[string]bool{}
			for d.More() {
				k, _ := d.Token()
				s, ok := k.(string)
				if !ok || s != strings.ToLower(s) || seen[s] || !value(depth+1) {
					return false
				}
				seen[s] = true
			}
			_, err = d.Token()
		case json.Delim('['):
			for d.More() {
				if !value(depth + 1) {
					return false
				}
			}
			_, err = d.Token()
		}
		return err == nil
	}
	return value(0)
}
