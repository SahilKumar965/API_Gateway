# Relay loopback measurements · 2026-12-14

Run `make bench > /tmp/relay.csv` from the repository root. Ctrl+C cancels the driver and active requests. [Raw CSV](results.csv) · [Driver](../cmd/bench/main.go)

Linux amd64, Intel Core i5-12500H, 16 logical CPUs available, about 14 GiB RAM, Go 1.26.8. A single process hosts the client, gateway, in-memory stores and httptest HTTP mocks. Each mock waits 2 ms including the forced primary 503. Logging writes to discard. Every path uses the same fixed chat body, client transport, 15 s client timeout and fixed-size worker pool. The warm path adds the cache opt-in header. The direct path posts to the mock without a gateway. Gateway budgets were 12 s overall and 5 s per attempt, global and provider limits 128 each, burst and rate each 1,000,000. Saturation used two permits.

Each path and concurrency pair gets 50 warm-up calls then three runs of 300. The table reports the median of each run-level statistic. Calls are per measured run. Latency in milliseconds spans request construction through reading the body. Error percentages include non-200 responses and transport failures. Heap is the end-of-run process snapshot in MiB. The CSV also records process allocation bytes per request.

| Path | Workers | Req/s | p50 | p95 | p99 | Error % | Calls | Heap |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| direct | 1 | 371.1 | 2.671 | 3.104 | 3.615 | 0.0 | 300.0 | 2.52 |
| direct | 10 | 3308.3 | 2.874 | 3.805 | 4.129 | 0.0 | 300.0 | 1.82 |
| direct | 50 | 14923.2 | 2.806 | 4.38 | 4.467 | 0.0 | 300.0 | 2.84 |
| proxy | 1 | 319.0 | 3.129 | 3.757 | 4.27 | 0.0 | 300.0 | 2.16 |
| proxy | 10 | 3444.0 | 2.891 | 3.505 | 3.694 | 0.0 | 300.0 | 2.99 |
| proxy | 50 | 15612.2 | 3.089 | 3.976 | 4.157 | 0.0 | 300.0 | 7.18 |
| warm | 1 | 8903.0 | 0.116 | 0.163 | 0.263 | 0.0 | 0.0 | 6.91 |
| warm | 10 | 65998.1 | 0.112 | 0.384 | 0.513 | 0.0 | 0.0 | 7.04 |
| warm | 50 | 76849.0 | 0.301 | 1.104 | 1.444 | 0.0 | 0.0 | 7.23 |
| fallback | 1 | 172.5 | 5.753 | 6.793 | 7.384 | 0.0 | 600.0 | 6.04 |
| fallback | 10 | 1602.8 | 6.19 | 7.384 | 7.769 | 0.0 | 600.0 | 9.01 |
| fallback | 50 | 6459.9 | 6.41 | 10.444 | 12.245 | 0.0 | 600.0 | 15.38 |
| saturation | 50 | 25787.6 | 0.735 | 4.101 | 4.856 | 97.67 | 7.0 | 12.34 |

Across 10,800 throughput requests, all responses were HTTP 200. Forced fallback took 5,400 upstream calls for 2,700 chats. The warm path made zero calls over 2,700 chats. The separate two-permit saturation experiment admitted 23 of 900 requests. Its throughput mostly measures fast rejections.

At one worker the median run p50 rose from 2.671 ms direct to 3.129 ms proxied. At 50 workers some proxied runs finished faster than direct. Short samples, OS timer resolution, scheduling, connection reuse and garbage collection can move these numbers substantially. The heap includes client and mock allocations and earlier paths. These results describe a synthetic local test. They cannot predict vendor latency, long-run capacity, or Redis and PostgreSQL overhead.
