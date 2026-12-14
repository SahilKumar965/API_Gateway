# Relay progress

Empty workspace, go version go1.26.8 linux/amd64. Ran go mod init relay.
- [x] 1 Mock demo. go fmt ./... hit read-only cache, switched to gofmt -w cmd internal. make demo required -buildvcs=false for empty git mount and socket permission. 8080 occupied, changed to 18080. Rerun passed 401, fallback 200 and primary 200.
- [x] 2 Reliability. make fmt, make race passed twice. SIGTERM exercised by demo cleanup.
- [x] 3 Provider fixtures. make fmt and make test passed. No paid smoke tests.
- [x] 4 Storage. go get initially failed in sandbox, then pinned drivers and ran go mod tidy. make up passed despite initial local image pull warnings (disabled pulls). Fixed test syntax after make fmt. make migrate integration and make race passed.
- [x] 5 Dashboard. make migrate seed, make test, make up and make integration passed. Temporary Playwright Core and Chrome checked pagination, filters, expanded attempts and mobile width, captured docs/dashboard.png.
- [x] 6 Release. See final verification below.

## Final verification · 2026-12-14

- Ran make verify, go vet -buildvcs=false -tags full ./... and go test -buildvcs=false -race -tags full ./... successfully. Used GOCACHE=/tmp/relay-go-cache because the workspace sandbox mounts the default cache read-only. Local socket tests required execution outside that sandbox.
- Ran GOPROXY=off make demo from a fresh source copy with an empty GOMODCACHE and GOCACHE, then reran the offline demo after review. The repository mount has no usable Git metadata for a literal checkout. Verified 401, backup, MISS, HIT, isolated MISS, 429 and Retry-After.
- Ran make up, make migrate, make seed and make integration. Ran bash examples/curl.sh and python3 examples/essay.py twice against Compose. Observed MISS then HIT. Stopping db preserved HTTP 200 and raised relay_lost_records_total to 1. Stopping redis produced 503 on chat and readiness. Restored services and ran make down. Rebuilt and reran make up migrate integration and make down after review. Volume and ignored .env retained.
- Ran python3 scripts/contract.py successfully for four example schemas. The separate openapi_spec_validator package was unavailable. Used PyYAML and jsonschema for example validation. A browser driver was initially absent, installed playwright-core 1.57.0 in /tmp only for local Chrome verification.
- Ran go test -buildvcs=false -run '^$' -fuzz FuzzParse -fuzztime 3s -parallel 2 ./internal/gateway successfully with 55,913 executions. Ran make bench twice, keeping the final 39 samples in docs/results.csv. Confirmed the throughput counts and zero errors with a CSV assertion.
- GitHub-hosted CI and live provider smoke tests were skipped. No external deployment or account changes. Next optional task is to confirm vendor model availability and arrange explicit approval before any paid test.

## Go lessons

1. Small interfaces let HTTP fixtures replace the real network endpoints.
2. A deferred receive releases a channel permit on every return path.
3. Private vendor structs isolate decoding from the public schema.
4. Build tags keep storage drivers outside the default dependency graph.
5. go:embed makes the dashboard part of the executable.
6. WaitGroup.Go starts a fixed number of workers. Each owns distinct latency indices, so the benchmark needs no shared append lock.

## Dashboard login follow-up

The dashboard served by make dev returned 401 for the .env password because dev generated a different operator key. Updated scripts/local.sh to reuse OPERATOR_KEY from .env for dev only. Ran bash -n scripts/local.sh and tested make demo and two dev starts on isolated loopback ports with a fresh .env. Both Basic logins returned HTTP 200 using the first password.

The original dev process on 19090 still rejected .env. Added optional Compose host port settings and ran RELAY_ADMIN_PORT=29090 RELAY_PUBLIC_PORT=28080 docker compose up -d --no-deps --wait relay primary backup with the existing database and Redis. Verified 401 anonymously and 200 using Basic auth for /admin and /admin/api/usage on 29090. Chrome rendered 653 records. Left both sessions running.

## Essay connector

Added a Gemini-only Compose overlay and a separate structured evaluation connector. docker compose config --quiet, make test and bash scripts/essay-fixture.sh passed. An offline container used a read-only mount of the essay app and obtained the expected 6.25/10 from fixture scores. Built and started the gemini service with --no-deps. GET /v1/models on 28081 returned 200 with essay-gemini. Live generation and changing the other project's active traffic require separate approval.

## Approved Gemini and essay backend connection

One approved synthetic request (100 output token cap) returned HTTP 503 from Gemini, request req_5307119a1a08ddcff0f6201b45e6fdf1. Dashboard verified one 2,740 ms upstream attempt with unknown tokens and cost. User declined another request. No retry sent.
Added opt-in relay handling to the approved neighboring backend. Original container referenced a missing source directory. Verified matching llm.py checksums before editing. Started an isolated copy with bash scripts/essay-local.sh on 28082. Original session unchanged. UI and /api/health returned 200. Backend GET /v1/models returned essay-gemini. Eight core tests and the network-disabled end-to-end fixture passed, including the weighted 6.25 synthetic score.

Key rotation follow-up: the .env edit postdated service creation. Ran make reload-gemini, verified HTTP 200 for /v1/models from the connected backend, app health and dashboard API. One previous Gemini 503 was visible. No new provider call sent.

## Flash-Lite switch

Updated essay-gemini revision 2 to gemini-3.5-flash-lite with one attempt, 60 seconds overall and a 66-second client timeout. Ran make test, Compose build gemini, bash scripts/essay-fixture.sh (including safe error mapping), make reload-gemini and restarted the local essay backend. Confirmed the running route, HTTP 200 on backend model discovery and UI health. Essay 1 remains saved with its prior failed status. No live generation or automatic resubmission.

Groq support: added an opt-in Groq gateway, essay provider selection and offline tests. Fixed a missing /openai prefix in the test fixture after the initial failure. make verify and bash scripts/essay-fixture.sh passed for Groq and Gemini. Compose overlay syntax checked using placeholder variables. No live Groq call, provider switch or credential rotation performed.
