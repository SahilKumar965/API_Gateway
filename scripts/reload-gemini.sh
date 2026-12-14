#!/usr/bin/env bash
# Refresh only Gemini, preserving the existing private essay link if attached.
set -euo pipefail
cd "$(dirname "$0")/.."
unset GEMINI_API_KEY Gemini_API_KEY RELAY_API_KEY OPERATOR_KEY
compose=(docker compose --env-file .env -f compose.yaml -f compose.gemini.yaml)
"${compose[@]}" config --quiet
link=false
if docker network inspect relay_essay_link >/dev/null 2>&1; then
  link=true
fi
"${compose[@]}" up -d --no-deps --wait --force-recreate gemini
if "$link"; then
  id=$("${compose[@]}" ps -q gemini)
  docker network connect --alias gemini relay_essay_link "$id"
fi
echo "Gemini configuration reloaded. No generation request was sent."
