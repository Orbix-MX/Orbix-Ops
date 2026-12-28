-- name: CreateApplication :one
INSERT INTO applications (
    id, name, description, source_type, local_path, repo_url, branch,
    runtime_type, runtime_version, working_dir,
    install_cmd, build_cmd, start_cmd,
    deploy_strategy, desired_port,
    health_check_path, health_check_interval_sec, health_check_timeout_sec, health_check_retries,
    restart_policy, desired_state, active_deployment_id,
    auto_deploy, keep_releases, is_draft, created_at, updated_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?,
    ?, ?, ?,
    ?, ?, ?,
    ?, ?,
    ?, ?, ?, ?,
    ?, ?, ?,
    ?, ?, ?, ?, ?
)
RETURNING *;

-- name: GetApplicationByID :one
SELECT * FROM applications WHERE id = ? LIMIT 1;

-- name: GetApplicationByName :one
SELECT * FROM applications WHERE name = ? LIMIT 1;

-- name: ListApplications :many
SELECT * FROM applications ORDER BY created_at DESC;

-- name: UpdateApplication :one
UPDATE applications
SET description = ?,
    source_type = ?,
    local_path = ?,
    repo_url = ?,
    branch = ?,
    runtime_type = ?,
    runtime_version = ?,
    working_dir = ?,
    install_cmd = ?,
    build_cmd = ?,
    start_cmd = ?,
    deploy_strategy = ?,
    desired_port = ?,
    health_check_path = ?,
    health_check_interval_sec = ?,
    health_check_timeout_sec = ?,
    health_check_retries = ?,
    restart_policy = ?,
    desired_state = ?,
    active_deployment_id = ?,
    auto_deploy = ?,
    keep_releases = ?,
    is_draft = ?,
    watch_paths = ?,
    updated_at = ?
WHERE id = ?
RETURNING *;

-- name: DeleteApplication :execrows
DELETE FROM applications WHERE id = ?;

-- name: CountApplications :one
SELECT COUNT(*) FROM applications;

-- name: SetAgentLogAccess :one
UPDATE applications SET agent_log_access = ?, updated_at = ? WHERE id = ? RETURNING *;
