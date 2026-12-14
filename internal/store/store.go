// Package store keeps response data separate from accounting metadata.
package store

import (
	"context"
	"math"
	"sync"
	"time"

	"relay/internal/provider"
)

type Attempt struct {
	Provider, Model, Outcome string
	MS                       int64
	Input, Output, Cost      *int64
}

type Record struct {
	Fallback                                            string
	ID, Tenant, Alias, Revision, Provider, Cache, Error string
	At                                                  time.Time
	MS                                                  int64
	Status                                              int
	Attempts                                            []Attempt
}

type Limits interface {
	Allow(context.Context, string, int, int) (int, error)
	Ready(context.Context) error
	Get(context.Context, string) (provider.Result, bool, error)
	Put(context.Context, string, provider.Result, time.Duration) error
}

type Journal interface {
	Write(context.Context, Record) error
	Read(context.Context, time.Time) ([]Record, bool, error)
}

type bucket struct {
	at     time.Time
	tokens float64
}

type entry struct {
	expires time.Time
	value   provider.Result
}

type Memory struct {
	Now     func() time.Time
	mu      sync.Mutex
	limits  map[string]bucket
	cache   map[string]entry
	records []Record
	dropped time.Time
}

func New() *Memory {
	return &Memory{Now: time.Now, limits: map[string]bucket{}, cache: map[string]entry{}}
}

func (m *Memory) Ready(context.Context) error { return nil }
func (m *Memory) Allow(_ context.Context, id string, burst, rate int) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.Now()
	b, ok := m.limits[id]
	if !ok {
		b.tokens = float64(burst)
	} else {
		b.tokens = min(float64(burst), b.tokens+now.Sub(b.at).Seconds()*float64(rate))
	}
	b.at = now
	retry := 0
	if b.tokens < 1 {
		retry = int(math.Ceil((1 - b.tokens) / float64(rate)))
	} else {
		b.tokens--
	}
	m.limits[id] = b
	return retry, nil
}

func (m *Memory) Get(_ context.Context, key string) (provider.Result, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.cache[key]
	if !ok || !m.Now().Before(v.expires) {
		delete(m.cache, key)
		return provider.Result{}, false, nil
	}
	return v.value, true, nil
}

func (m *Memory) Put(_ context.Context, key string, v provider.Result, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.cache) >= 128 {
		for k := range m.cache {
			delete(m.cache, k)
			break
		}
	}
	m.cache[key] = entry{m.Now().Add(ttl), v}
	return nil
}

func (m *Memory) Write(_ context.Context, r Record) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.records) >= 5000 {
		m.dropped = m.records[0].At
		m.records = m.records[1:]
	}
	m.records = append(m.records, r)
	return nil
}

func (m *Memory) Read(_ context.Context, since time.Time) ([]Record, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Record
	for i := len(m.records) - 1; i >= 0; i-- {
		if r := m.records[i]; !r.At.Before(since) {
			out = append(out, r)
		}
	}
	return out, !m.dropped.Before(since), nil
}
