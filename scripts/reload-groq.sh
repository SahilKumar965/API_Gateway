#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
unset GROQ_API_KEY RELAY_API_KEY OPERATOR_KEY
if ! grep -Eq '^GROQ_API_KEY=.+$' .env; then
  echo 'Set GROQ_API_KEY in .env with a fresh Groq key. XAI_API_KEY belongs to a different provider.' >&2
  exit 1
fi
compose=(docker compose --env-file .env -f compose.yaml -f compose.groq.yaml)
"${compose[@]}" up -d --build --wait --force-recreate --no-deps groq
if docker network inspect relay_essay_link >/dev/null 2>&1; then
  docker network connect --alias groq relay_essay_link "$("${compose[@]}" ps -q groq)"
fi
echo "Groq gateway ready on 28083. No generation request was sent."
