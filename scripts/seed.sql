BEGIN;
WITH data AS (
SELECT n, md5(random()::text) AS id, now() - (i*75+random()*70)*interval '1 second' AS started
FROM generate_series(0,47) i CROSS JOIN LATERAL generate_series(1, (9+4*sin(i*.42)+3*cos(i*.91))::int) n
), numbered AS (
SELECT *,row_number() OVER (ORDER BY started DESC) AS j FROM data
), inserted AS (
INSERT INTO requests(id,tenant,alias,revision,started,ms,status,provider,cache,error_code,fallback)
SELECT 'req_'||id,'synthetic',CASE WHEN j%5=0 THEN 'review' ELSE 'feedback' END,'demo',started,
CASE WHEN j%4=0 THEN 3 ELSE 30+j*73%365 END,CASE WHEN j%37=0 THEN 503 ELSE 200 END,
CASE WHEN j%7=2 THEN 'backup' ELSE 'primary' END,
CASE WHEN j%7=2 OR j%37=0 THEN 'BYPASS' WHEN j%4=0 THEN 'HIT' ELSE 'MISS' END,
CASE WHEN j%37=0 THEN 'upstream_unavailable' ELSE '' END,CASE WHEN j%7=2 THEN 'upstream_unavailable' ELSE '' END
FROM numbered RETURNING *
)
INSERT INTO provider_attempts
SELECT id,seq,CASE WHEN seq=1 THEN 'primary' ELSE 'backup' END,'essay',ms/(CASE WHEN fallback='' THEN 1 ELSE 2 END),
CASE WHEN success THEN 'stop' ELSE 'upstream_unavailable' END,
CASE WHEN success THEN 120 END,CASE WHEN success THEN 45 END,CASE WHEN success THEN 60000 END
FROM inserted CROSS JOIN LATERAL generate_series(1,CASE WHEN fallback='' THEN 1 ELSE 2 END) seq
CROSS JOIN LATERAL (SELECT status=200 AND (fallback='' OR seq=2) AS success) z WHERE cache!='HIT';
COMMIT;
