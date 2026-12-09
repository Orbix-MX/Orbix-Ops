-- +goose Up
-- +goose StatementBegin

CREATE TABLE webhook_events (
    id              TEXT PRIMARY KEY,
    app_id          TEXT NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    delivery_id     TEXT NOT NULL UNIQUE,
    provider        TEXT NOT NULL DEFAULT 'github',
    event_type      TEXT NOT NULL,
    branch          TEXT NOT NULL DEFAULT '',
    commit_sha      TEXT NOT NULL DEFAULT '',
    signature_valid INTEGER NOT NULL DEFAULT 0 CHECK (signature_valid IN (0, 1)),
    status          TEXT NOT NULL CHECK (status IN ('accepted', 'ignored', 'rejected', 'duplicate')),
    reason          TEXT NOT NULL DEFAULT '',
    deployment_id   TEXT NOT NULL DEFAULT '',
    received_at     TEXT NOT NULL
);

CREATE INDEX idx_webhook_events_app_received ON webhook_events(app_id, received_at DESC);

CREATE TABLE deployment_jobs (
    id            TEXT PRIMARY KEY,
    app_id        TEXT NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    deployment_id TEXT NOT NULL DEFAULT '',
    trigger_type  TEXT NOT NULL CHECK (trigger_type IN ('manual', 'webhook', 'rollback')),
    status        TEXT NOT NULL CHECK (status IN ('queued', 'running', 'completed', 'failed', 'cancelled')),
    attempts      INTEGER NOT NULL DEFAULT 0,
    max_attempts  INTEGER NOT NULL DEFAULT 2,
    last_error    TEXT NOT NULL DEFAULT '',
    created_at    TEXT NOT NULL,
    started_at    TEXT,
    finished_at   TEXT
);

CREATE INDEX idx_deployment_jobs_status_created ON deployment_jobs(status, created_at ASC);
CREATE INDEX idx_deployment_jobs_app ON deployment_jobs(app_id, created_at DESC);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS deployment_jobs;
DROP TABLE IF EXISTS webhook_events;
-- +goose StatementEnd
