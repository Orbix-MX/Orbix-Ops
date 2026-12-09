-- name: InsertWebhookEvent :one
INSERT INTO webhook_events (
    id, app_id, delivery_id, provider, event_type, branch, commit_sha,
    signature_valid, status, reason, deployment_id, received_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?
)
RETURNING *;

-- name: GetWebhookEventByDeliveryID :one
SELECT * FROM webhook_events WHERE delivery_id = ? LIMIT 1;

-- name: ListWebhookEventsByApp :many
SELECT * FROM webhook_events
WHERE app_id = ?
ORDER BY received_at DESC
LIMIT ?;

-- name: CreateDeploymentJob :one
INSERT INTO deployment_jobs (
    id, app_id, deployment_id, trigger_type, status, attempts, max_attempts, last_error, created_at, started_at, finished_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
)
RETURNING *;

-- name: GetNextQueuedDeploymentJob :one
SELECT * FROM deployment_jobs
WHERE status = 'queued'
ORDER BY created_at ASC
LIMIT 1;

-- name: UpdateDeploymentJob :one
UPDATE deployment_jobs
SET deployment_id = ?,
    status = ?,
    attempts = ?,
    last_error = ?,
    started_at = ?,
    finished_at = ?
WHERE id = ?
RETURNING *;

-- name: FailInFlightDeployments :execrows
UPDATE deployments
SET status = 'failed',
    error_message = ?,
    finished_at = ?
WHERE status IN ('queued', 'preparing', 'cloning', 'installing', 'building', 'starting', 'checking_health', 'promoting', 'rolling_back');

-- name: FailInFlightDeploymentJobs :execrows
UPDATE deployment_jobs
SET status = 'failed',
    last_error = ?,
    finished_at = ?
WHERE status = 'running';
