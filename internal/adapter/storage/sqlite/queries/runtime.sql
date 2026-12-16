-- name: UpsertAppEnvVar :one
INSERT INTO application_env_vars (
    id, app_id, key, value_plain, value_ciphertext, value_nonce, is_secret, key_version, updated_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?
)
ON CONFLICT(app_id, key) DO UPDATE SET
    value_plain = excluded.value_plain,
    value_ciphertext = excluded.value_ciphertext,
    value_nonce = excluded.value_nonce,
    is_secret = excluded.is_secret,
    key_version = excluded.key_version,
    updated_at = excluded.updated_at
RETURNING *;

-- name: ListAppEnvVars :many
SELECT * FROM application_env_vars
WHERE app_id = ?
ORDER BY key ASC;

-- name: DeleteAppEnvVar :execrows
DELETE FROM application_env_vars
WHERE app_id = ? AND key = ?;

-- name: UpsertSystemSecret :one
INSERT INTO secrets (
    id, name, scope, value_ciphertext, value_nonce, key_version, created_at, updated_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?
)
ON CONFLICT(name) DO UPDATE SET
    scope = excluded.scope,
    value_ciphertext = excluded.value_ciphertext,
    value_nonce = excluded.value_nonce,
    key_version = excluded.key_version,
    updated_at = excluded.updated_at
RETURNING *;

-- name: GetSystemSecretByName :one
SELECT * FROM secrets WHERE name = ? LIMIT 1;

-- name: DeleteSystemSecretByName :execrows
DELETE FROM secrets WHERE name = ?;

-- name: CreateProcessInstance :one
INSERT INTO process_instances (
    id, app_id, deployment_id, pid, port, status, restart_count, started_at, stopped_at, last_health_status, last_health_checked_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
)
RETURNING *;

-- name: UpdateProcessInstance :one
UPDATE process_instances
SET pid = ?,
    status = ?,
    restart_count = ?,
    stopped_at = ?,
    last_health_status = ?,
    last_health_checked_at = ?
WHERE id = ?
RETURNING *;

-- name: GetLatestProcessInstanceByApp :one
SELECT * FROM process_instances
WHERE app_id = ?
ORDER BY started_at DESC
LIMIT 1;

-- name: MarkStaleProcessesStopped :execrows
UPDATE process_instances
SET status = 'stopped',
    stopped_at = ?
WHERE status IN ('starting', 'running');
