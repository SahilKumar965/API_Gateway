//go:build full

package gateway

import (
	"io"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"relay/internal/store"
)

func TestShared(t *testing.T) {
	if os.Getenv("RELAY_INTEGRATION") != "1" {
		t.Skip("use make integration")
	}
	a, b := setup(t), setup(t)
	var calls atomic.Int32
	for _, g := range []*Gateway{a, b} {
		closeAll, e := g.Full()
		if e != nil {
			t.Fatal(e)
		}
		defer closeAll()
		g.Burst = 3
		fixture(t, g, "primary", func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if calls.Load() == 1 {
				w.WriteHeader(503)
				return
			}
			io.WriteString(w, strings.Replace(success, `{"choices"`, `{"usage":{"prompt_tokens":1000,"completion_tokens":250},"choices"`, 1))
		})
		fixture(t, g, "backup", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, success) })
	}
	prefix := id()
	for _, g := range []*Gateway{a, b} {
		for k, v := range g.keys {
			v.ID = prefix + v.ID
			g.keys[k] = v
		}
	}
	since := time.Now().Add(-time.Second)
	for i, c := range []struct {
		g        *Gateway
		k, cache string
	}{{a, key, "BYPASS"}, {a, key, "MISS"}, {b, key, "HIT"}, {b, key + "2", "MISS"}} {
		w := request(t.Context(), c.g, c.k, input)
		if w.Code != 200 || w.Header().Get("X-Relay-Cache") != c.cache {
			t.Fatal(i, w.Code)
		}
	}
	if calls.Load() != 3 || request(t.Context(), b, key, input).Code != 429 {
		t.Fatal("shared limits")
	}
	rows, _, err := a.Journal.Read(t.Context(), since)
	if err != nil {
		t.Fatal(err)
	}
	var records []store.Record
	for _, r := range rows {
		if strings.HasPrefix(r.Tenant, prefix) {
			records = append(records, r)
		}
	}
	if len(records) != 5 || len(records[4].Attempts) != 2 || len(records[2].Attempts) != 0 || *records[3].Attempts[0].Cost != 400000 {
		t.Fatal(records)
	}
}
