//go:build full

package gateway

import (
	"errors"
	"os"

	"relay/internal/store"
)

func (g *Gateway) Full() (func(), error) {
	addr, url, secret := os.Getenv("REDIS_ADDR"), os.Getenv("DATABASE_URL"), os.Getenv("CACHE_SECRET")
	if addr == "" || url == "" || len(secret) < 32 {
		return nil, errors.New("missing full profile settings")
	}
	db, e := store.OpenPostgres(url)
	if e != nil {
		return nil, errors.New("database configuration")
	}
	redis := store.OpenRedis(addr)
	g.secret = []byte(secret)
	g.Journal = db
	g.Limits = redis
	return func() { db.Close(); redis.Close() }, nil
}
