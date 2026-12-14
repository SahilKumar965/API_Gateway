package gateway

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"relay/internal/store"
)

//go:embed dashboard.html
var page []byte
var bounds = []int64{5, 25, 100, 500, 1000, 5000, 12000, 60000}

type Metrics struct {
	mu                                              sync.Mutex
	requests, failed, fallback, hits, attempts, sum int64
	buckets                                         [8]int64
}

func (m *Metrics) observe(r store.Record) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requests++
	m.sum += r.MS
	if r.Status != 200 {
		m.failed++
	}
	if r.Fallback != "" {
		m.fallback++
	}
	if r.Cache == "HIT" {
		m.hits++
	}
	m.attempts += int64(len(r.Attempts))
	for i, n := range bounds {
		if r.MS <= n {
			m.buckets[i]++
		}
	}
}

func (g *Gateway) prom(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	m := &g.metrics
	m.mu.Lock()
	var b strings.Builder
	for k, v := range map[string]int64{"requests": m.requests, "errors": m.failed, "fallbacks": m.fallback, "cache_hits": m.hits, "attempts": m.attempts, "lost_records": int64(g.Lost.Load())} {
		fmt.Fprintf(&b, "# TYPE relay_%s_total counter\nrelay_%s_total %d\n", k, k, v)
	}
	fmt.Fprintln(&b, "# TYPE relay_duration_seconds histogram")
	for i, n := range bounds {
		fmt.Fprintf(&b, "relay_duration_seconds_bucket{le=\"%g\"} %d\n", float64(n)/1000, m.buckets[i])
	}
	fmt.Fprintf(&b, "relay_duration_seconds_bucket{le=\"+Inf\"} %d\nrelay_duration_seconds_sum %g\nrelay_duration_seconds_count %d\n", m.requests, float64(m.sum)/1000, m.requests)
	m.mu.Unlock()
	fmt.Fprint(w, b.String())
}

func (g *Gateway) Operator(secret string) (http.Handler, error) {
	digest := sha256.Sum256([]byte(secret))
	if _, ok := g.keys[digest]; ok || len(strings.TrimSpace(secret)) < 32 {
		return nil, fmt.Errorf("set a separate OPERATOR_KEY (32+ characters)")
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Request-ID", "req_"+id())
		w.Header().Set("Content-Security-Policy", "default-src 'none'; connect-src 'self'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
		k, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if name, password, ok := r.BasicAuth(); ok && name == "operator" {
			k = password
		}
		hash := sha256.Sum256([]byte(k))
		if subtle.ConstantTimeCompare(hash[:], digest[:]) != 1 {
			w.Header().Set("WWW-Authenticate", `Basic realm="Relay"`)
			if r.URL.Path == "/admin" && r.Method == http.MethodGet {
				http.Error(w, `Relay dashboard — sign-in required

Open this address in a private browser window if your editor shows no login prompt.
Use the username operator and enter only the value of OPERATOR_KEY.

For make dev, restart the local server after changing .env. If your session
printed a temporary OPERATOR_KEY at startup, that session uses the printed key.`, http.StatusUnauthorized)
				return
			}
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != "GET" {
			http.Error(w, "Read only", 405)
			return
		}
		switch r.URL.Path {
		case "/admin":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(page)
		case "/metrics":
			g.prom(w)
		case "/admin/api/usage":
			g.usage(w, r)
		default:
			http.NotFound(w, r)
		}
	}), nil
}

type summary struct {
	Total, Success, Fallback, Hit, Eligible, Unknown, Page int
	P50, P95                                               int64
	Cost                                                   string
	Partial                                                bool
	Lost                                                   uint64
	Traffic                                                [48][3]int
	Rows                                                   []store.Record
	Models, Providers                                      []string
	Since                                                  time.Time
}

func (g *Gateway) usage(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	window := map[string]time.Duration{"": time.Hour, "15m": 15 * time.Minute, "1h": time.Hour, "24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour}[query.Get("time")]
	n, err := strconv.Atoi(query.Get("page"))
	if window == 0 || query.Has("page") && (err != nil || n < 1) || n > 500 {
		http.Error(w, "Invalid range", 400)
		return
	}
	s := summary{Page: max(1, n), Lost: g.Lost.Load(), Since: time.Now().Add(-window)}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	rows, partial, e := g.Journal.Read(ctx, s.Since)
	if e != nil {
		http.Error(w, "Accounting unavailable", 503)
		return
	}
	s.Partial = partial
	var durations []int64
	cost := new(big.Int)
	for _, row := range rows {
		if !slices.Contains(s.Models, row.Alias) {
			s.Models = append(s.Models, row.Alias)
		}
		if row.Provider != "" && !slices.Contains(s.Providers, row.Provider) {
			s.Providers = append(s.Providers, row.Provider)
		}
		if v := query.Get("model"); v != "" && row.Alias != v {
			continue
		}
		if v := query.Get("provider"); v != "" && row.Provider != v {
			continue
		}
		if v := query.Get("status"); v != "" && strconv.Itoa(row.Status) != v {
			continue
		}
		bucket := min(47, max(0, int(row.At.Sub(s.Since)/(window/48))))
		group := 0
		if row.Status == 200 {
			s.Success++
		} else {
			group = 2
		}
		if row.Fallback != "" {
			s.Fallback++
			if row.Status == 200 {
				group = 1
			}
		}
		s.Traffic[bucket][group]++
		if row.Cache != "BYPASS" {
			s.Eligible++
		}
		if row.Cache == "HIT" {
			s.Hit++
		}
		for _, a := range row.Attempts {
			if a.Cost == nil {
				s.Unknown++
			} else {
				cost.Add(cost, big.NewInt(*a.Cost))
			}
		}
		durations = append(durations, row.MS)
		if s.Total/10 == s.Page-1 {
			s.Rows = append(s.Rows, row)
		}
		s.Total++
	}
	s.Cost = new(big.Rat).SetFrac(cost, big.NewInt(100000000)).FloatString(8)
	slices.Sort(durations)
	if s.Total > 0 {
		s.P50 = durations[(50*s.Total-1)/100]
		s.P95 = durations[(95*s.Total-1)/100]
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(s)
}
