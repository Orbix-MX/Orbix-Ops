-- name: CreateAgentToken :one
INSERT INTO agent_tokens (id,name,token_hash,scopes,app_ids,created_at,expires_at) VALUES (?,?,?,?,?,?,?) RETURNING *;

-- name: GetAgentToken :one
SELECT * FROM agent_tokens WHERE id = ?;

-- name: ListAgentTokens :many
SELECT * FROM agent_tokens ORDER BY created_at DESC, id;

-- name: RevokeAgentToken :exec
UPDATE agent_tokens SET revoked_at = COALESCE(revoked_at, ?) WHERE id = ?;

-- name: TouchAgentToken :exec
UPDATE agent_tokens SET last_used_at = ? WHERE id = ? AND revoked_at IS NULL AND (last_used_at IS NULL OR last_used_at <= ?);

-- name: ListAgentReadEvents :many
WITH reads AS (
 SELECT CASE WHEN json_valid(metadata_json) THEN metadata_json ELSE '{}' END AS meta, created_at
 FROM audit_events WHERE action = 'mcp.read' AND created_at >= ?
), decoded AS (
 SELECT json_extract(meta, '$.token_id') AS token_id,
        json_extract(meta, '$.token_name') AS token_name,
        json_extract(meta, '$.app') AS app,
        COALESCE(json_extract(meta, '$.calls'), 0) AS calls,
        COALESCE(json_extract(meta, '$.entries'), 0) AS entries, created_at
 FROM reads
)
SELECT CAST(json_object('token_id', token_id, 'token_name', MAX(COALESCE(token_name, '')),
       'app', COALESCE(app, ''), 'calls', SUM(calls), 'entries', SUM(entries)) AS TEXT) AS metadata_json,
       CAST(MAX(created_at) AS TEXT) AS created_at
FROM decoded
WHERE typeof(token_id) = 'text' AND token_id <> ''
  AND typeof(calls) = 'integer' AND calls >= 0
  AND typeof(entries) = 'integer' AND entries >= 0
  AND (token_name IS NULL OR typeof(token_name) = 'text')
  AND (app IS NULL OR typeof(app) = 'text')
GROUP BY token_id, app
ORDER BY token_id, app;
