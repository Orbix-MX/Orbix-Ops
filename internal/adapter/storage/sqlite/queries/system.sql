-- name: InsertAuditEvent :exec
INSERT INTO audit_events (
    id, actor, action, resource_type, resource_id, outcome, metadata_json, created_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?
);

-- name: ListRecentAuditEvents :many
SELECT * FROM audit_events
ORDER BY created_at DESC
LIMIT ?;

-- name: UpsertSystemSetting :exec
INSERT INTO system_settings (key, value, updated_at)
VALUES (?, ?, ?)
ON CONFLICT(key) DO UPDATE SET
    value = excluded.value,
    updated_at = excluded.updated_at;

-- name: GetSystemSetting :one
SELECT * FROM system_settings WHERE key = ? LIMIT 1;
