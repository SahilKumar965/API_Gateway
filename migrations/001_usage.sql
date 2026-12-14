BEGIN;
CREATE TABLE IF NOT EXISTS requests(
 id text PRIMARY KEY, tenant text NOT NULL, alias text NOT NULL, revision text NOT NULL,
 started timestamptz NOT NULL, ms bigint NOT NULL, status int NOT NULL,
 provider text NOT NULL, cache text NOT NULL, error_code text NOT NULL);
CREATE INDEX IF NOT EXISTS requests_time ON requests(started DESC);
CREATE INDEX IF NOT EXISTS requests_tenant_time ON requests(tenant,started DESC);
CREATE TABLE IF NOT EXISTS provider_attempts(
 request_id text REFERENCES requests(id) ON DELETE CASCADE, seq int CHECK(seq BETWEEN 1 AND 2),
 provider text NOT NULL, model text NOT NULL, ms bigint NOT NULL, outcome text NOT NULL,
 input_tokens bigint,output_tokens bigint,cost_units bigint, PRIMARY KEY(request_id,seq));
ALTER TABLE requests ADD COLUMN IF NOT EXISTS fallback text NOT NULL DEFAULT '';
COMMIT;
