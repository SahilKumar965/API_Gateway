.PHONY: demo dev build fmt vet test race up migrate down integration seed bench verify
.DEFAULT_GOAL := build
demo dev:
	@bash scripts/local.sh $@
build:
	go build -buildvcs=false -o bin/ ./cmd/...
fmt:
	gofmt -w cmd internal
vet:
	go vet -buildvcs=false ./...
test:
	go test -buildvcs=false ./...
race:
	go test -buildvcs=false -race ./...
up:
	@bash scripts/env.sh
	docker compose up -d --build --wait
migrate:
	docker compose exec -T db psql -U postgres -v ON_ERROR_STOP=1 < migrations/001_usage.sql
down:
	docker compose down
integration:
	CGO_ENABLED=0 go test -tags full -buildvcs=false -c -o bin/integration ./internal/gateway
	docker compose run --rm --no-deps -e RELAY_INTEGRATION=1 -v "$(CURDIR)/bin/integration:/test:ro" -v "$(CURDIR)/mock.json:/mock.json:ro" --entrypoint /test relay -test.run TestShared -test.v
seed:
	docker compose exec -T db psql -U postgres -v ON_ERROR_STOP=1 < scripts/seed.sql
bench:
	@go run -buildvcs=false ./cmd/bench
verify: vet test race build
	@test -z "$$(gofmt -l cmd internal)"
	@echo 'Local checks passed. Run make demo, make bench and make up migrate integration separately. No live calls.'

.PHONY: reload-gemini
reload-gemini:
	@bash scripts/reload-gemini.sh

.PHONY: reload-groq essay-groq essay-gemini
reload-groq:
	@bash scripts/reload-groq.sh
essay-groq: reload-groq
	@ESSAY_PROVIDER=groq bash scripts/essay-local.sh
essay-gemini:
	@ESSAY_PROVIDER=gemini bash scripts/essay-local.sh
