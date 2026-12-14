// Command bench measures both sides of a loopback gateway in one Go process.
package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"relay/internal/gateway"
	"relay/internal/provider"
)

const body = `{"model":"feedback","messages":[{"role":"user","content":"Suggest an edit. Rain cools the city."}],"temperature":0,"max_tokens":256,"stream":false}`

var calls atomic.Int64

func mock(code int) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		calls.Add(1)
		select {
		case <-r.Context().Done():
			return
		case <-time.After(2 * time.Millisecond):
		}
		w.WriteHeader(code)
		if code == 200 {
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"Add an example."},"finish_reason":"stop"}],"usage":{"prompt_tokens":12,"completion_tokens":5,"total_tokens":17}}`)
		}
	}))
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	slog.SetDefault(slog.New(slog.NewJSONHandler(io.Discard, nil)))
	os.Setenv("RELAY_API_KEY", rand.Text()+rand.Text())
	os.Setenv("SECOND_KEY", rand.Text()+rand.Text())
	primary, backup := mock(200), mock(503)
	defer primary.Close()
	defer backup.Close()
	fmt.Println("path,workers,run,n,rps,p50_ms,p95_ms,p99_ms,error_pct,upstream_calls,heap_mib,alloc_bytes_per_request")
	for _, path := range []string{"direct", "proxy", "warm", "fallback", "saturation"} {
		if ctx.Err() != nil {
			return
		}
		url := primary.URL
		if path != "direct" {
			data, e := os.ReadFile("mock.json")
			if e != nil {
				log.Fatal(e)
			}
			var c gateway.Config
			if json.Unmarshal(data, &c) != nil {
				log.Fatal("config")
			}
			c.Global = 128
			c.PerProvider = 128
			c.Burst = 1000000
			c.Rate = 1000000
			c.Attempts = 2
			c.TTL = 300
			c.AttemptMS = 5000
			c.OverallMS = 12000
			if path == "saturation" {
				c.Global = 2
				c.PerProvider = 2
			}
			c.Providers["primary"] = gateway.Backend{Kind: "mock", URL: primary.URL}
			c.Providers["backup"] = gateway.Backend{Kind: "mock", URL: primary.URL}
			if path == "fallback" {
				c.Providers["primary"] = gateway.Backend{Kind: "mock", URL: backup.URL}
			}
			f, e := os.CreateTemp("", "relay-bench")
			if e != nil {
				log.Fatal(e)
			}
			json.NewEncoder(f).Encode(c)
			f.Close()
			g, e := gateway.Load(f.Name())
			os.Remove(f.Name())
			if e != nil {
				log.Fatal(e)
			}
			server := httptest.NewServer(g)
			defer server.Close()
			url = server.URL + "/v1/chat/completions"
		}
		client := provider.NewClient()
		client.Timeout = 15 * time.Second
		for _, workers := range []int{1, 10, 50} {
			if path == "saturation" && workers != 50 {
				continue
			}
			for run := 0; run <= 3; run++ {
				n := 300
				if run == 0 {
					n = 50
				}
				lat := make([]time.Duration, n)
				var failed atomic.Int64
				calls.Store(0)
				var before, after runtime.MemStats
				runtime.ReadMemStats(&before)
				var wg sync.WaitGroup
				start := time.Now()
				for i := range workers {
					wg.Go(func() {
						for j := i; j < n && ctx.Err() == nil; j += workers {
							t := time.Now()
							r, _ := http.NewRequestWithContext(ctx, "POST", url, strings.NewReader(body))
							r.Header.Set("Content-Type", "application/json")
							r.Header.Set("Authorization", "Bearer "+os.Getenv("RELAY_API_KEY"))
							if path == "warm" {
								r.Header.Set("X-Relay-Cache-Mode", "allow")
							}
							resp, e := client.Do(r)
							if e != nil {
								failed.Add(1)
							} else {
								_, e = io.Copy(io.Discard, resp.Body)
								resp.Body.Close()
								if e != nil || resp.StatusCode != 200 {
									failed.Add(1)
								}
							}
							lat[j] = time.Since(t)
						}
					})
				}
				wg.Wait()
				elapsed := time.Since(start)
				if ctx.Err() != nil {
					return
				}
				runtime.ReadMemStats(&after)
				if run == 0 {
					continue
				}
				slices.Sort(lat)
				p := func(x int) float64 { return float64(lat[(x*n-1)/100]) / 1e6 }
				fmt.Printf("%s,%d,%d,%d,%.1f,%.3f,%.3f,%.3f,%.2f,%d,%.2f,%d\n", path, workers, run, n, float64(n)/elapsed.Seconds(), p(50), p(95), p(99), 100*float64(failed.Load())/float64(n), calls.Load(), float64(after.HeapAlloc)/(1<<20), (after.TotalAlloc-before.TotalAlloc)/uint64(n))
			}
		}
		client.CloseIdleConnections()
	}
}
