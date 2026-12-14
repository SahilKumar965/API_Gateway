package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"relay/internal/provider"
	"relay/internal/store"
)

type Target struct{ Provider, Model string }
type Route struct {
	Alias, Revision         string
	Fallback, ReplayTimeout bool
	Targets                 []Target
}

type Tenant struct {
	ID, Key         string
	Aliases         []string
	Fallback, Cache bool
}

type Backend struct{ Kind, URL, Key string }
type Config struct {
	Burst, Rate, TTL                                    int
	Prices                                              map[string]Price
	Providers                                           map[string]Backend
	Routes                                              []Route
	Tenants                                             []Tenant
	OverallMS, AttemptMS, Attempts, Global, PerProvider int
}

type Provider interface {
	Complete(context.Context, provider.Request) (provider.Result, *provider.Failure)
}

type Gateway struct {
	metrics  Metrics
	Limits   store.Limits
	Journal  store.Journal
	Lost     atomic.Uint64
	secret   []byte
	mu       sync.Mutex
	cooldown map[Target]time.Time
	Config
	keys    map[[32]byte]Tenant
	routes  map[string]Route
	clients map[string]Provider
	global  chan struct{}
	slots   map[string]chan struct{}
}

func Load(path string) (*Gateway, error) {
	bad := errors.New("invalid configuration or credentials")
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	g := &Gateway{
		Config: Config{
			Burst: 10, Rate: 1, TTL: 300,
			OverallMS: 12000, AttemptMS: 5000, Attempts: 2,
			Global: 32, PerProvider: 8,
		},
		keys: make(map[[32]byte]Tenant), routes: make(map[string]Route),
		clients: make(map[string]Provider), slots: make(map[string]chan struct{}),
	}
	d := json.NewDecoder(f)
	d.DisallowUnknownFields()
	if d.Decode(&g.Config) != nil || d.Decode(new(any)) != io.EOF {
		return nil, bad
	}
	if g.Global < 1 || g.Global > 10000 || g.PerProvider < 1 || g.PerProvider > 10000 {
		return nil, bad
	}
	if g.Attempts < 1 || g.Attempts > 2 || g.OverallMS < 1 || g.OverallMS > 60000 || g.AttemptMS < 1 || g.AttemptMS > 60000 {
		return nil, bad
	}
	if g.Burst < 1 || g.Burst > 10000000 || g.Rate < 1 || g.Rate > 10000000 || g.TTL < 1 || g.TTL > 86400 {
		return nil, bad
	}
	for _, p := range g.Prices {
		if _, e := time.Parse(time.DateOnly, p.Date); e != nil || p.InputCents < 0 || p.OutputCents < 0 || p.InputCents > 1000000 || p.OutputCents > 1000000 {
			return nil, bad
		}
	}
	mem := store.New()
	g.Limits = mem
	g.Journal = mem
	g.secret = makeRandom()
	g.cooldown = make(map[Target]time.Time)
	g.global = make(chan struct{}, g.Global)
	client := provider.NewClient()
	valid := regexp.MustCompile("^[a-zA-Z0-9_.-]{1,80}$").MatchString
	for name, p := range g.Providers {
		if !valid(name) {
			return nil, bad
		}
		secret := ""
		switch p.Kind {
		case "mock":
			if !regexp.MustCompile("^http://127[.]0[.]0[.]1:[0-9]{1,5}$").MatchString(p.URL) || p.Key != "" {
				return nil, bad
			}
			port, _ := strconv.Atoi(strings.TrimPrefix(p.URL, "http://127.0.0.1:"))
			if port < 1 || port > 65535 {
				return nil, bad
			}
		case "openai", "gemini", "groq":
			secret = os.Getenv(p.Key)
			if secret == "" || p.URL != "" {
				return nil, bad
			}
			if p.Kind == "groq" && p.Key != "GROQ_API_KEY" {
				return nil, bad
			}
			p.URL = "https://api.openai.com"
			if p.Kind == "groq" {
				p.URL = "https://api.groq.com/openai"
			}
			if p.Kind == "gemini" {
				p.URL = "https://generativelanguage.googleapis.com"
			}
		default:
			return nil, bad
		}
		g.clients[name] = provider.HTTP{URL: p.URL, Kind: p.Kind, Key: secret, Client: client}
		g.slots[name] = make(chan struct{}, g.PerProvider)
	}
	for _, r := range g.Routes {
		if !valid(r.Alias) || !valid(r.Revision) || g.routes[r.Alias].Alias != "" || len(r.Targets) < 1 || len(r.Targets) > 2 {
			return nil, bad
		}
		if len(r.Targets) == 2 && r.Targets[0] == r.Targets[1] {
			return nil, bad
		}
		for _, t := range r.Targets {
			kind := g.Providers[t.Provider].Kind
			if g.clients[t.Provider] == nil {
				return nil, bad
			}
			switch kind {
			case "groq":
				if t.Model != "openai/gpt-oss-20b" {
					return nil, bad
				}
			case "gemini":
				if t.Model != "gemini-2.5-flash" && t.Model != "gemini-3.6-flash" && t.Model != "gemini-3.5-flash-lite" {
					return nil, bad
				}
			case "openai":
				if t.Model != "gpt-4.1-mini" {
					return nil, bad
				}
			default:
				if !valid(t.Model) {
					return nil, bad
				}
			}
		}
		g.routes[r.Alias] = r
	}
	ids := map[string]bool{}
	for _, t := range g.Tenants {
		k := os.Getenv(t.Key)
		hash := sha256.Sum256([]byte(k))
		if len(strings.TrimSpace(k)) < 32 || g.keys[hash].ID != "" || !valid(t.ID) || ids[t.ID] || len(t.Aliases) == 0 {
			return nil, bad
		}
		ids[t.ID] = true
		for _, a := range t.Aliases {
			if g.routes[a].Alias == "" {
				return nil, bad
			}
		}
		g.keys[hash] = t
	}
	if len(ids) == 0 {
		return nil, bad
	}
	return g, nil
}
