package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8081", "listen")
	mode := flag.String("mode", "success", "success, 503, 429, delay or malformed")
	file := flag.String("file", "", "local mode file")
	delay := flag.Duration("delay", 6*time.Second, "delay duration")
	flag.Parse()
	s := http.Server{Addr: *addr, ReadTimeout: 5 * time.Second, WriteTimeout: 30 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			return
		}
		if _, err := io.Copy(io.Discard, http.MaxBytesReader(w, r.Body, 2<<20)); err != nil {
			w.WriteHeader(400)
			return
		}
		m := *mode
		if *file != "" {
			if b, e := os.ReadFile(*file); e == nil {
				m = string(b)
			}
		}
		switch m {
		case "503":
			w.WriteHeader(503)
			return
		case "429":
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(429)
			return
		case "delay":
			select {
			case <-r.Context().Done():
				return
			case <-time.After(*delay):
			}
		case "malformed":
			fmt.Fprint(w, "{")
			return
		case "success":
		default:
			w.WriteHeader(500)
			return
		}
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"Add a concrete example."},"finish_reason":"stop"}],"usage":{"prompt_tokens":12,"completion_tokens":5,"total_tokens":17}}`)
	})}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		if err := s.ListenAndServe(); err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()
	<-ctx.Done()
	drain, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	s.Shutdown(drain)
}
