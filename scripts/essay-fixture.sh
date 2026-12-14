#!/usr/bin/env bash
set -eu
backend=${ESSAY_BACKEND:-"$(pwd)/../Automated-Essay-Scoring-System-main/backend"}
test -f "$backend/app/services/llm.py"
CGO_ENABLED=0 go test -buildvcs=false -c -o bin/essay-test ./internal/gateway
docker run --rm --network none --read-only --tmpfs /tmp --workdir /fixture \
  -e PYTHONDONTWRITEBYTECODE=1 -e PYTHONPATH=/backend:/fixture -e ESSAY_FIXTURE=1 \
  -v "$PWD/groq.json:/groq.json:ro" \
  -v "$backend/app:/backend/app:ro" \
  -v "$PWD/bin/essay-test:/test:ro" -v "$PWD/gemini.json:/gemini.json:ro" \
  -v "$PWD/scripts/check_essay.py:/fixture/check_essay.py:ro" \
  --entrypoint /test "${ESSAY_IMAGE:-essayautomatedscoring-backend:latest}" \
  -test.run '^Test(Gemini|Groq)Essay$' -test.v
