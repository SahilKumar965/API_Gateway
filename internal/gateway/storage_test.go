package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"relay/internal/provider"
	"relay/internal/store"
)

func TestCache(t *testing.T) {
	g := setup(t)
	g.Burst = 100
	mem := g.Limits.(*store.Memory)
	now := time.Now()
	mem.Now = func() time.Time { return now }
	var calls atomic.Int32
	fixture(t, g, "primary", func(w http.ResponseWriter, r *http.Request) { calls.Add(1); io.WriteString(w, success) })
	a := request(t.Context(), g, key, input)
	b := request(t.Context(), g, key, input)
	if calls.Load() != 1 || a.Header().Get("X-Request-ID") == b.Header().Get("X-Request-ID") || a.Body.String() == b.Body.String() {
		t.Fatal("cache identity")
	}
	for _, s := range []string{strings.Replace(input, "essay", "another", 1), strings.Replace(input, "0}", "1}", 1), strings.Replace(input, "0}", `0,"max_tokens":6}`, 1)} {
		request(t.Context(), g, key, s)
	}
	request(t.Context(), g, key+"2", input)
	now = now.Add(301 * time.Second)
	request(t.Context(), g, key, input)
	r := g.routes["feedback"]
	r.Revision = "2"
	g.routes["feedback"] = r
	request(t.Context(), g, key, input)
	if calls.Load() != 7 {
		t.Fatal(calls.Load())
	}
}

func TestLimitAndPrice(t *testing.T) {
	m := store.New()
	now := time.Now()
	m.Now = func() time.Time { return now }
	for _, want := range []int{0, 0, 1, 0} {
		n, _ := m.Allow(t.Context(), "a", 2, 1)
		if n != want {
			t.Fatal(n)
		}
		if n == 1 {
			now = now.Add(time.Second)
		}
	}
	p := Price{"2026-12-14", 200, 800}
	u := &provider.Usage{Input: 1000, Output: 250}
	if *p.cost(u) != 400000 || p.cost(nil) != nil || (Price{}).cost(u) != nil {
		t.Fatal("cost")
	}
}

type broken struct{ *store.Memory }

func (broken) Write(context.Context, store.Record) error            { return errors.New("down") }
func (broken) Allow(context.Context, string, int, int) (int, error) { return 0, errors.New("down") }
func (broken) Ready(context.Context) error                          { return errors.New("down") }
func TestPrivacyAndFailure(t *testing.T) {
	g := setup(t)
	var buf bytes.Buffer
	old := slog.Default()
	defer slog.SetDefault(old)
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	fixture(t, g, "primary", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, success) })
	fixture(t, g, "backup", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		io.WriteString(w, "provider-sentinel")
	})
	request(t.Context(), g, key, input)
	r := g.routes["feedback"]
	r.Targets = r.Targets[1:]
	g.routes["feedback"] = r
	w := request(t.Context(), g, key, input)
	buf.Write(w.Body.Bytes())
	rows, _, _ := g.Journal.Read(t.Context(), time.Time{})
	json.NewEncoder(&buf).Encode(rows)
	if strings.Contains(buf.String(), "sentinel") {
		t.Fatal("leaked data")
	}
	g = setup(t)
	fixture(t, g, "primary", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, success) })
	g.Journal = broken{}
	if request(t.Context(), g, key, input).Code != 200 || g.Lost.Load() != 1 {
		t.Error("accounting")
	}
	g.Limits = broken{}
	if request(t.Context(), g, key, input).Code != 503 {
		t.Error("limit failure")
	}
}

type noCache struct{ *store.Memory }

func (noCache) Get(context.Context, string) (provider.Result, bool, error) {
	return provider.Result{}, false, errors.New("down")
}

func TestCacheUnavailable(t *testing.T) {
	g := setup(t)
	g.Limits = noCache{store.New()}
	fixture(t, g, "primary", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, success) })
	w := request(t.Context(), g, key, input)
	if w.Code != 200 || w.Header().Get("X-Relay-Cache") != "BYPASS" {
		t.Fatal(w.Code)
	}
}
