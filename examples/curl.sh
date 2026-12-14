#!/usr/bin/env bash
set -eu
curl -si http://127.0.0.1:18080/v1/chat/completions \
  -H "Authorization: Bearer ${RELAY_API_KEY:?export a demo key}" \
  -H 'Content-Type: application/json' \
  -H "X-Relay-Cache-Mode: ${CACHE_MODE:-off}" \
  --data-binary "@$(dirname "$0")/essay.json"
