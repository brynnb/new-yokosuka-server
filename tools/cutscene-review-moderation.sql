\set ON_ERROR_STOP on

\if :{?hide_reviewer}
-- An explicit reviewer UUID is required for the write. Never bulk-hide by IP:
-- more than one reviewer can share an address.
WITH hidden AS (
    UPDATE cutscene_review_feedback
    SET hidden_at = now()
    WHERE reviewer_id = :'hide_reviewer'::uuid
      AND hidden_at IS NULL AND deleted_at IS NULL
    RETURNING id
)
SELECT count(*) AS comments_hidden FROM hidden;
\else
\if :{?reviewer}
\else
\set reviewer ''
\endif
\if :{?ip}
\else
\set ip ''
\endif

SELECT id, reviewer_id, host(client_ip) AS client_ip, scene_id, position_ms,
       submitted_at, comment
FROM cutscene_review_feedback
WHERE hidden_at IS NULL AND deleted_at IS NULL
  AND (NULLIF(:'reviewer', '') IS NULL OR reviewer_id = NULLIF(:'reviewer', '')::uuid)
  AND (NULLIF(:'ip', '') IS NULL OR client_ip = NULLIF(:'ip', '')::inet)
ORDER BY id DESC
LIMIT 100;
\endif
