-- +goose Up
CREATE TABLE agent_tokens (
 id TEXT PRIMARY KEY, name TEXT NOT NULL, token_hash BLOB NOT NULL,
 scopes TEXT NOT NULL CHECK(json_valid(scopes)), app_ids TEXT NOT NULL CHECK(json_valid(app_ids)),
 created_at TEXT NOT NULL, expires_at TEXT NOT NULL, last_used_at TEXT, revoked_at TEXT
);
CREATE UNIQUE INDEX agent_tokens_active_name ON agent_tokens(name) WHERE revoked_at IS NULL;
CREATE INDEX audit_events_action_time ON audit_events(action, created_at);

-- +goose Down
DROP INDEX audit_events_action_time;
DROP TABLE agent_tokens;
