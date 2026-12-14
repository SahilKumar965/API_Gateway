package main

import (
	"context"
	"flag"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"relay/internal/gateway"
)

func main() {
	path := flag.String("config", "mock.json", "configuration file")
	probe := flag.Bool("probe", false, "health check")
	flag.Parse()
	if *probe {
		r, e := http.Get("http://127.0.0.1:18080/readyz")
		if e != nil || r.StatusCode != 200 {
			os.Exit(1)
		}
		r.Body.Close()
		return
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	g, e := gateway.Load(*path)
	if e != nil {
		log.Fatal(e)
	}
	addr := "127.0.0.1:18080"
	if os.Getenv("RELAY_FULL") == "1" {
		closeAll, err := g.Full()
		if err != nil {
			log.Fatal(err)
		}
		defer closeAll()
		if os.Getenv("RELAY_CONTAINER") == "1" {
			addr = ":18080"
		}
	}
	handler, err := g.Operator(os.Getenv("OPERATOR_KEY"))
	if err != nil {
		log.Fatal(err)
	}
	opAddr := "127.0.0.1:19090"
	if addr == ":18080" {
		opAddr = ":19090"
	}
	op := &http.Server{Addr: opAddr, Handler: handler, ReadTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: time.Minute}
	go func() {
		if err := op.ListenAndServe(); err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	s := &http.Server{Addr: addr, Handler: g, ReadTimeout: 10 * time.Second, WriteTimeout: 75 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		if e := s.ListenAndServe(); e != http.ErrServerClosed {
			log.Fatal(e)
		}
	}()
	<-ctx.Done()
	drain, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	s.Shutdown(drain)
	op.Shutdown(drain)
}
