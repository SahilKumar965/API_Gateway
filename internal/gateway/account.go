package gateway

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"relay/internal/provider"
	"relay/internal/store"
)

type Price struct {
	Date                    string
	InputCents, OutputCents int64
}

// Cost is in hundred-millionths of a dollar.
func (p Price) cost(u *provider.Usage) *int64 {
	if u == nil || p.Date == "" {
		return nil
	}
	v := u.Input*p.InputCents + u.Output*p.OutputCents
	return &v
}

func (g *Gateway) cacheKey(t Tenant, r Route, q provider.Request) string {
	mac := hmac.New(sha256.New, g.secret)
	json.NewEncoder(mac).Encode([]any{"v1", t.ID, r, q, g.Providers})
	return fmt.Sprintf("relay:cache:%x", mac.Sum(nil))
}

func (g *Gateway) record(ctx context.Context, r store.Record) {
	g.metrics.observe(r)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 150*time.Millisecond)
	defer cancel()
	if g.Journal.Write(ctx, r) != nil {
		g.Lost.Add(1)
	}
	slog.Info("request", "id", r.ID, "status", r.Status, "alias", r.Alias, "provider", r.Provider, "cache", r.Cache, "ms", r.MS, "error", r.Error)
}
