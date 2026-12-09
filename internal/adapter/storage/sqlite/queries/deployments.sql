-- name: CreateDeployment :one
INSERT INTO deployments (
    id, app_id, sequence_num, commit_sha, commit_message,
    trigger_type, status, release_dir, assigned_port,
    error_message, log_path, started_at, finished_at, created_at
) VALUES (
    ?, ?, ?, ?, ?,
    ?, ?, ?, ?,
    ?, ?, ?, ?, ?
)
RETURNING *;

-- name: GetDeploymentByID :one
SELECT * FROM deployments WHERE id = ? LIMIT 1;

-- name: ListDeploymentsByApp :many
SELECT * FROM deployments
WHERE app_id = ?
ORDER BY sequence_num DESC
LIMIT ?;

-- name: NextDeploymentSequence :one
SELECT CAST(COALESCE(MAX(sequence_num), 0) + 1 AS INTEGER) FROM deployments WHERE app_id = ?;

-- name: UpdateDeploymentStatus :one
UPDATE deployments
SET status = ?,
    commit_sha = ?,
    commit_message = ?,
    release_dir = ?,
    assigned_port = ?,
    error_message = ?,
    log_path = ?,
    started_at = ?,
    finished_at = ?
WHERE id = ?
RETURNING *;
