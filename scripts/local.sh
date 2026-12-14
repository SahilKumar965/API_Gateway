set -euo pipefail
make -s build
tmp=$(mktemp -d)
pids=()
cleanup(){ for pid in "${pids[@]}"; do kill "$pid" 2>/dev/null || true; done; wait; rm -f "$tmp/mode"; rmdir "$tmp"; }
trap cleanup EXIT
trap 'exit 0' INT TERM
key(){ od -An -N32 -tx1 /dev/urandom | tr -d ' \n'; }
export RELAY_API_KEY=$(key) SECOND_KEY=$(key)
if [[ $1 == dev ]]; then
 # Read just the operator key. A dotenv file is not a shell script.
 bash scripts/env.sh
 OPERATOR_KEY=$(awk '/^OPERATOR_KEY=/ { sub(/^OPERATOR_KEY=/,""); sub(/\r$/,""); print; exit }' .env)
 if [[ ${#OPERATOR_KEY} -lt 32 ]]; then
   echo "Set OPERATOR_KEY in .env to a random unquoted value of at least 32 characters." >&2
   exit 1
 fi
 export OPERATOR_KEY
else
 export OPERATOR_KEY=$(key)
fi
printf success >"$tmp/mode"
bin/mockprovider -file "$tmp/mode" & pids+=($!)
bin/mockprovider -addr 127.0.0.1:8082 & pids+=($!)
bin/relay & pids+=($!)
for port in 8081 8082 18080; do
 curl -fs --retry 5 --retry-connrefused "http://127.0.0.1:$port/healthz" >/dev/null
done
for pid in "${pids[@]}"; do kill -0 "$pid"; done
if [[ $1 == dev ]]; then
 echo "export RELAY_API_KEY=$RELAY_API_KEY SECOND_KEY=$SECOND_KEY MODE=$tmp/mode"
 echo "Dashboard http://127.0.0.1:19090/admin — username operator, password from OPERATOR_KEY in .env"
 wait -n
 exit
fi
url=http://127.0.0.1:18080/v1/chat/completions
ask(){ curl -si "$url" -H "Authorization: Bearer $1" -H 'Content-Type: application/json' -H 'X-Relay-Cache-Mode: allow' -d '{"model":"feedback","messages":[{"role":"user","content":"Suggest an edit. Rain cools the city."}],"temperature":0}'; }
check(){ local result; result=$(ask "$1"); echo "$result"; grep -qi "$2" <<<"$result"; }
check invalid '401 Unauthorized'
printf 503 >"$tmp/mode"
check "$RELAY_API_KEY" 'X-Relay-Provider: backup'
printf success >"$tmp/mode"
check "$RELAY_API_KEY" 'X-Relay-Provider: primary'
check "$RELAY_API_KEY" 'X-Relay-Cache: HIT'
check "$SECOND_KEY" 'X-Relay-Cache: MISS'
for i in {1..12}; do ask "$RELAY_API_KEY" >/dev/null; done
check "$RELAY_API_KEY" 'Retry-After:'
