# Relay · AI API gateway

**[Open the interactive dashboard demo](https://sahilkumar965.github.io/API_Gateway/)** · Explore synthetic traffic, filter by provider, and expand a request to see each fallback attempt. No sign-in or API key required.

An application asks for essay feedback through one logical model. Relay validates the chat, enforces a tenant budget, and chooses a permitted provider. An operator can trace each attempt without collecting the paragraph. The default profile uses two loopback HTTP mocks and in-memory state. No cloud account or API purchase is needed.

![Relay's private dashboard with seeded synthetic usage](docs/dashboard.png)

## 60-second start

Tested with Go 1.26.8 on Linux amd64. Use Bash, Make and curl for the wrappers. The default Go binaries only use the standard library.

```sh
make demo
```

Expect 401, a backup 200 after a forced primary 503, a primary MISS then HIT, a different tenant's MISS, and 429 with Retry-After. The script creates random credentials, starts three processes and stops them on exit. It needs free loopback ports 18080, 19090, 8081 and 8082. Port 8080 was in use during development.

For an interactive session run `make dev`, copy its generated export line into a second terminal and keep it private. Use a throwaway shell with history disabled. Stop the stack with Ctrl+C. The [Python client](examples/essay.py) needs only Python 3.

```sh
curl -i http://127.0.0.1:18080/v1/chat/completions \
  -H "Authorization: Bearer $RELAY_API_KEY" \
  -H 'Content-Type: application/json' --data-binary @examples/essay.json
python3 examples/essay.py
```

To run directly with Go, set three distinct random keys of at least 32 characters in RELAY_API_KEY, SECOND_KEY and OPERATOR_KEY. Start `go run ./cmd/mockprovider`, `go run ./cmd/mockprovider -addr 127.0.0.1:8082` and `go run ./cmd/relay` from the repository root in separate terminals. Use `-buildvcs=false` after `go run` for an incomplete Git mount.

## Three-minute interview walkthrough

Use a fresh `make dev` session. Open [Traffic overview](http://127.0.0.1:19090/admin) with HTTP Basic username **operator** and the value of OPERATOR_KEY from .env as the password. Enter only the value after the equals sign. The dev launcher creates .env on first use and reads this unquoted password at startup. Restart make dev after changing it. If your browser remembers an old login, open a private window. Decline password saving. Relay's JavaScript never reads credentials. Use Refresh after each change.

```sh
bash examples/curl.sh
printf 503 > "$MODE"
bash examples/curl.sh
printf success > "$MODE"
python3 examples/essay.py
python3 examples/essay.py
RELAY_API_KEY="$SECOND_KEY" python3 examples/essay.py
for i in {1..12}; do bash examples/curl.sh | grep -Ei '^HTTP|^Retry-After'; done
```

1. The first uncached request returns the alias feedback and 17 synthetic tokens.
2. Expand the backup row using the request ID. The primary reports upstream_503, the backup finishes with stop. Both attempts share one request ID.
3. The Python calls opt in. Compare MISS with HIT. The hit has a fresh ID, original token metadata and zero new calls. The other tenant misses.
4. The burst consumes the remaining credit. Retry-After tells the client when to try again. Refresh to see the success rate fall.
5. Explain why the timeout case differs. Use `printf delay > "$MODE"` and the uncached curl client. A timeout may follow a billable submission, so Relay stops. Other modes are 429, malformed and success. Only the local mock reads this file.

## Architecture

```mermaid
flowchart LR
  Client --> Public[Public HTTP · 18080]
  Public --> Auth[Key and input checks]
  Auth --> Limit[Token bucket]
  Limit --> Cache[Optional cache]
  Cache --> Router[Route and permits]
  Router --> Primary
  Router -->|Both permissions| Backup
  Router --> Journal[Usage journal]
  Cache -->|Hit| Journal
  Operator --> Private[Private HTTP · 19090]
  Private --> Journal
  Private --> Metrics[Process metrics]
```

```mermaid
sequenceDiagram
  participant C as Client
  participant R as Relay
  participant P as Primary
  participant B as Backup
  participant J as Journal
  C->>R: feedback
  R->>P: resolved essay model
  P-->>R: 503
  R->>R: check budget and permissions
  R->>B: one sequential attempt
  B-->>R: text and usage
  R->>R: encode one response
  R->>J: one request and two attempts
  R-->>C: 200 with fallback metadata
```

Start reading at [ServeHTTP and route](internal/gateway/api.go). The provider interface is defined by its caller. The [HTTP adapter](internal/provider/provider.go) shares a transport and propagates cancellation. A nonblocking channel send reserves capacity and deferred receives release it. The [storage interfaces](internal/store/store.go) keep redis and SQL types outside routing. The full build adds go-redis v9.17.2 for pooled Redis calls and lib/pq v1.10.9 for database/sql. go.sum pins module checksums. No vendor SDK or frontend build is required.

## Contract and compatibility

See [OpenAPI](docs/openapi.yaml), [example input](examples/essay.json) and [provider verification notes](docs/providers.md). This is a small text-only API with its own models listing.

| Feature | Support |
| --- | --- |
| GET /healthz and /readyz | Process and required limiter readiness, boolean on success |
| GET /v1/models | Bearer auth, returns a models array of permitted aliases |
| POST /v1/chat/completions | Bearer auth, one assistant choice, stop, length or content_filter |
| Optional controls | temperature 0–1 default 0.7, max_tokens 1–2048 default 256, stream false |
| Unsupported | Streaming, tools, images, SDK compatibility guarantees, client-selected URLs or keys |
| Operator only | GET /admin, /admin/api/usage and /metrics on 19090 |

Send one UTF-8 application/json object up to 256 KiB with 1–32 nonblank text messages. An optional first system message precedes alternating user and assistant turns ending with user. Unknown fields, duplicate keys and nulls are rejected. Upstream response limit is 1 MiB. Each response has X-Request-ID. Chat successes include X-Relay-Provider, X-Relay-Fallback and X-Relay-Cache. The response model stays logical. Missing usage is omitted. A refusal has fixed text and content_filter.

Errors look like `{"error":{"code":"rate_limited","message":"Too Many Requests","request_id":"req_example"}}`. The HTTP status is the broad category. Read error.code for the cause.

| HTTP | Meaning |
| --- | --- |
| 400 / 401 / 403 | Invalid chat, invalid key, or alias outside the tenant allowlist |
| 413 / 415 | Body too large or incorrect media type |
| 429 | Local rate_limited with Retry-After in seconds |
| 502 | Invalid upstream, interrupted response, connection failure or upstream 502 |
| 503 | capacity, dependency, cooldown, upstream_503 or upstream_throttled |
| 504 | timeout or upstream_504 |

## Configuration and failure policies

Configuration is read once at startup. Use [mock.json](mock.json) locally. Provider and tenant key fields name environment variables. The [live template](live.json) has separate routes with fallback and caching disabled. Only local fixtures have exercised those vendor adapters. Live testing can incur charges and requires separate approval.

| JSON field or environment variable | Default or purpose |
| --- | --- |
| providers | Named loopback mock endpoints, or fixed HTTPS hosts for openai and gemini |
| routes | Unique alias, revision and one or two ordered provider/model targets |
| tenants | Unique ID and key, aliases, explicit fallback and cache permissions |
| overallMS / attemptMS / attempts | 12000 from validation, 5000 per call, at most 2 total |
| global / perProvider | 32 and 8 active calls per process, excess fails immediately |
| burst / rate | 10 requests initially and 1 per second per tenant |
| ttl | 300 seconds for opt-in caching |
| prices | provider/model with date and integer inputCents and outputCents per million |
| OPERATOR_KEY | Distinct operator credential, also accepted as a bearer token for scrapers |
| RELAY_FULL | Set to 1 with the full build for REDIS_ADDR, CACHE_SECRET and DATABASE_URL |
| RELAY_CONTAINER | Compose-only binding inside the isolated network, host ports published on loopback |

- A route's fallback flag and a tenant's fallback flag together authorize the second destination for each permitted alias. Review both before changing targets and bump the revision. The lab tenant cannot fall back. Never send real student content to the demo. No redirect following or speculative provider calls.
- Backup is eligible on HTTP 429, 502, 503, 504 or a failure before acquiring a connection. Retry-After creates a process-local target cooldown. Authentication, invalid payloads, partial output and refusals stop routing. A local attempt timeout requires explicit route replayTimeout permission and remaining overall budget. Treat the retry as potentially billable.
- Each validated chat, including a cache hit, consumes limit credit. Redis executes the bucket atomically using server time and expires idle keys. Redis limiter failure closes admission and fails readiness. Cache-only errors bypass the cache. PostgreSQL failure preserves completions, increments relay_lost_records_total and can make the dashboard unavailable. A 150 ms write context bounds best-effort recording after encoding. There is no durable retry queue.
- Cache requires tenant permission, X-Relay-Cache-Mode set to allow and temperature zero. Temperature zero gives no determinism guarantee. Only primary stop completions are stored. Keys HMAC the tenant, route, provider configuration and normalized request. Cached outputs may contain sensitive text. Local memory caps entries at 128 and checks expiry on read. Compose disables Redis snapshots and append-only persistence. No request coalescing is implemented.
- Gateway lookup uses SHA-256 digests of high-entropy keys. The generated .env is private and ignored. Keep it with the Compose volume so the database password remains consistent. Logs and accounting exclude content and raw secrets. Tunnel or terminate TLS before any remote access, isolate the operator listener, secure storage links and replace demo secrets. The development HTTP listeners are for local use only.

## Full stack and accounting

Use Docker Compose v2 or newer with a local daemon. Stop make dev first. The first build downloads images and Go modules. Run from a shell without exported dev credentials since shell variables override .env.

```sh
make up
make migrate
make seed
make integration
# View the operator dashboard using OPERATOR_KEY from the generated .env
make down
```

The two mock services share Relay's network namespace on distinct loopback ports. Redis and PostgreSQL have no host ports. The migration runs on a fresh database and can be reapplied. Seed adds synthetic records each time, including an illustrative review alias. Integration runs two gateway objects against these services with unique test tenants. Shutdown retains PostgreSQL data. To simulate a full-stack outage of the primary use `PRIMARY_MODE=503 docker compose up -d --no-deps primary`, then repeat with success. Avoid cached inputs.

The dashboard filters the latest 5,000 validated chats in the selected window and flags truncation. Local memory retains only the latest 5,000 writes. The provider filter uses the final destination. Pages contain ten rows. Latency uses nearest-rank percentiles of integer milliseconds through response encoding. Success counts HTTP 200 over all matching rows. Fallback counts requests routed to a backup. Cache rate divides hits by hits plus misses. Prometheus counters and histogram restart with the process and exclude seeded rows. For a private scraper set its bearer token to OPERATOR_KEY.

Each journal transaction records a unique request and numbered attempts. Charges use integer hundred-millionths of USD. Synthetic input at 200 cents/M and output at 800 cents/M gives (1000 × 200 + 250 × 800) / 100000000 = $0.004. A cache hit adds zero cost. Missing usage or prices leave an attempt unknown. Totals show known estimates only and are unsuitable for invoices. PostgreSQL retains records until cleanup. Example manual 30-day policy after backup and authorization, with cascading attempt deletion:

```sh
docker compose exec db psql -U postgres -c "DELETE FROM requests WHERE started < now() - interval '30 days'"
```

## Checks and troubleshooting

| Make target | Equivalent from project root |
| --- | --- |
| demo / dev | bash scripts/local.sh demo or dev |
| fmt / vet | gofmt -w cmd internal or go vet -buildvcs=false ./... |
| test / race | go test -buildvcs=false ./... with optional -race, requires a C compiler for race |
| build | go build -buildvcs=false -o bin/ ./cmd/... |
| up | bash scripts/env.sh then docker compose up -d --build --wait |
| migrate / seed | docker compose exec -T db psql -U postgres -v ON_ERROR_STOP=1 with stdin from migrations/001_usage.sql or scripts/seed.sql |
| integration | Compile the full-tag test binary and run TestShared inside Compose, see exact commands in [Makefile](Makefile) |
| down | docker compose down |
| bench | go run -buildvcs=false ./cmd/bench |
| verify | vet, test, race, build and clean gofmt check |

Run `python3 scripts/contract.py` with PyYAML and jsonschema for the four inline examples. CI also checks the full build. No provider keys are needed. [Verification log](PROGRESS.md) and [measured benchmark results](docs/benchmark.md) include limitations.

- Address in use means another profile may be running. Stop that session before restarting. A 401 after make dev restarts means the key changed.
- Unexpected HIT during outage simulation means Relay served cached output. The curl script defaults to bypass.
- If readyz returns 503 check Redis health with `docker compose ps`. If usage fails check the database and rerun make migrate. Do not print the resolved Compose configuration into shared logs.
- Next steps include approved vendor smoke tests, external TLS termination, durable accounting and database-side aggregation for larger windows. Streaming, tools, billing and automatic model selection remain out of scope.

### Running Compose alongside make dev

If the dev server already owns 18080 and 19090, start Compose on a separate pair of ports. Use a fresh terminal to avoid exported credentials overriding .env.

```sh
RELAY_PUBLIC_PORT=28080 RELAY_ADMIN_PORT=29090 make up
```

Open [the Compose dashboard](http://127.0.0.1:29090/admin) in a standalone browser. Use username `operator` and the value of `OPERATOR_KEY` from .env. This dashboard shows PostgreSQL records. Send requests to port 28080 to see them here. The dev session on 19090 has its own credentials and in-memory history. Repeat the port settings when recreating Compose services.

See [optional Gemini essay connection](docs/providers.md#optional-essay-connection) for the separate service on port 28081 and offline scoring test.
