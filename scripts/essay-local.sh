#!/usr/bin/env bash
set -euC
cd "$(dirname "$0")/.."
umask 077
if [[ ! -e .env.essay.local ]]; then
 for name in ESSAY_DB_PASSWORD ESSAY_JWT_SECRET; do
   printf '%s=%s\n' "$name" "$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')"
 done >.env.essay.local
fi
unset RELAY_API_KEY
export ESSAY_PROVIDER=${ESSAY_PROVIDER:-gemini}
case "$ESSAY_PROVIDER" in
 gemini|groq) ;;
 *) echo "Select gemini or groq" >&2; exit 2 ;;
esac
compose=(docker compose --env-file .env --env-file .env.essay.local -f compose.yaml -f compose.essay.yaml)
case "${1:-up}" in
 up)
   id=$(docker compose -f compose.yaml -f "compose.$ESSAY_PROVIDER.yaml" ps -q "$ESSAY_PROVIDER")
   [[ -n "$id" ]] || { echo 'Start the selected provider service first.' >&2; exit 1; }
   docker network inspect relay_essay_link >/dev/null 2>&1 || docker network create --internal relay_essay_link
   if [[ -z $(docker inspect -f '{{with index .NetworkSettings.Networks "relay_essay_link"}}{{.IPAddress}}{{end}}' "$id") ]]; then
     docker network connect --alias "$ESSAY_PROVIDER" relay_essay_link "$id"
   fi
   "${compose[@]}" up -d --wait essay-ui
   # nginx resolves its upstream when it starts. Refresh it after replacing the backend.
   "${compose[@]}" exec -T essay-ui nginx -s reload
   ;;
 stop) "${compose[@]}" stop essay-ui essay-backend essay-db ;;
 *) echo 'Use up or stop' >&2; exit 2 ;;
esac
