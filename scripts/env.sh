set -euC
umask 077
if [ ! -e .env ]; then
 for name in RELAY_API_KEY SECOND_KEY OPERATOR_KEY CACHE_SECRET POSTGRES_PASSWORD; do
 printf '%s=%s\n' "$name" "$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')"
 done >.env
fi
