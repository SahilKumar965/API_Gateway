//go:build full

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	_ "github.com/lib/pq"
	"github.com/redis/go-redis/v9"

	"relay/internal/provider"
)

type Redis struct{ client *redis.Client }

func OpenRedis(addr string) *Redis {
	return &Redis{redis.NewClient(&redis.Options{Addr: addr, MaxRetries: -1, PoolSize: 32, ContextTimeoutEnabled: true, DialTimeout: 150 * time.Millisecond, ReadTimeout: 150 * time.Millisecond, WriteTimeout: 150 * time.Millisecond, PoolTimeout: 150 * time.Millisecond})}
}

func (r *Redis) Close()                          { r.client.Close() }
func (r *Redis) Ready(ctx context.Context) error { return r.client.Ping(ctx).Err() }

const script = `
local t=redis.call("TIME")
local now=t[1]*1000000+t[2]
local cap,rate=tonumber(ARGV[1])*1000000,tonumber(ARGV[2])
local b=redis.call("HMGET",KEYS[1],"at","credit")
local tokens=cap
if b[1] then tokens=math.min(cap,b[2]+math.max(0,now-b[1])*rate) end
local wait=0
if tokens>=1000000 then tokens=tokens-1000000 else wait=math.ceil((1000000-tokens)/(rate*1000000)) end
redis.call("HSET",KEYS[1],"at",now,"credit",tokens)
redis.call("EXPIRE",KEYS[1],math.ceil(cap/(rate*1000000))+1)
return wait`

func (r *Redis) Allow(ctx context.Context, id string, burst, rate int) (int, error) {
	return r.client.Eval(ctx, script, []string{"relay:limit:" + id}, burst, rate).Int()
}

func (r *Redis) Get(ctx context.Context, k string) (provider.Result, bool, error) {
	var v provider.Result
	b, e := r.client.Get(ctx, k).Bytes()
	if e == redis.Nil {
		return v, false, nil
	}
	if e != nil {
		return v, false, e
	}
	if json.Unmarshal(b, &v) != nil || len(v.Choices) != 1 || v.Choices[0].Finish != "stop" {
		return v, false, errors.New("invalid cache entry")
	}
	return v, true, nil
}

func (r *Redis) Put(ctx context.Context, k string, v provider.Result, ttl time.Duration) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	return r.client.Set(ctx, k, b, ttl).Err()
}

type Postgres struct{ *sql.DB }

func OpenPostgres(url string) (*Postgres, error) {
	db, e := sql.Open("postgres", url)
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(12)
	return &Postgres{db}, nil
}

func (p *Postgres) Write(ctx context.Context, r Record) error {
	tx, e := p.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	_, e = tx.ExecContext(ctx, "INSERT INTO requests(id,tenant,alias,revision,started,ms,status,provider,cache,error_code,fallback) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)", r.ID, r.Tenant, r.Alias, r.Revision, r.At, r.MS, r.Status, r.Provider, r.Cache, r.Error, r.Fallback)
	if e != nil {
		return e
	}
	for i, a := range r.Attempts {
		_, e = tx.ExecContext(ctx, "INSERT INTO provider_attempts(request_id,seq,provider,model,ms,outcome,input_tokens,output_tokens,cost_units) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)", r.ID, i+1, a.Provider, a.Model, a.MS, a.Outcome, a.Input, a.Output, a.Cost)
		if e != nil {
			return e
		}
	}
	return tx.Commit()
}

func (p *Postgres) Read(ctx context.Context, since time.Time) ([]Record, bool, error) {
	rows, e := p.QueryContext(ctx, `SELECT id,tenant,alias,revision,started,ms,status,provider,cache,error_code,fallback,
(SELECT json_agg(json_build_object('Provider',a.provider,'Model',model,'MS',a.ms,'Outcome',outcome,'Input',input_tokens,'Output',output_tokens,'Cost',cost_units) ORDER BY seq) FROM provider_attempts a WHERE a.request_id=r.id)
FROM requests r WHERE started >= $1 ORDER BY started DESC,id LIMIT 5001`, since)
	if e != nil {
		return nil, false, e
	}
	defer rows.Close()
	var out []Record
	for rows.Next() {
		if len(out) == 5000 {
			return out, true, nil
		}
		var r Record
		var b []byte
		if e = rows.Scan(&r.ID, &r.Tenant, &r.Alias, &r.Revision, &r.At, &r.MS, &r.Status, &r.Provider, &r.Cache, &r.Error, &r.Fallback, &b); e != nil {
			return nil, false, e
		}
		if b != nil {
			if e = json.Unmarshal(b, &r.Attempts); e != nil {
				return nil, false, e
			}
		}
		out = append(out, r)
	}
	return out, false, rows.Err()
}
