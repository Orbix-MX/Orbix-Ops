-- +goose Up
-- +goose StatementBegin

CREATE TABLE system_settings (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE applications (
    id                        TEXT PRIMARY KEY,
    name                      TEXT NOT NULL UNIQUE,
    description               TEXT NOT NULL DEFAULT '',
    repo_url                  TEXT NOT NULL,
    branch                    TEXT NOT NULL DEFAULT 'main',
    runtime_type              TEXT NOT NULL CHECK (runtime_type IN ('auto', 'python', 'go')),
    runtime_version           TEXT NOT NULL DEFAULT '',
    working_dir               TEXT NOT NULL DEFAULT '.',
    install_cmd               TEXT NOT NULL DEFAULT '',
    build_cmd                 TEXT NOT NULL DEFAULT '',
    start_cmd                 TEXT NOT NULL DEFAULT '',
    deploy_strategy           TEXT NOT NULL DEFAULT 'blue-green' CHECK (deploy_strategy IN ('blue-green', 'recreate')),
    desired_port              INTEGER NOT NULL DEFAULT 0 CHECK (desired_port >= 0 AND desired_port <= 65535),
    health_check_path         TEXT NOT NULL DEFAULT '/health',
    health_check_interval_sec INTEGER NOT NULL DEFAULT 10 CHECK (health_check_interval_sec > 0),
    health_check_timeout_sec  INTEGER NOT NULL DEFAULT 5 CHECK (health_check_timeout_sec > 0),
    health_check_retries      INTEGER NOT NULL DEFAULT 3 CHECK (health_check_retries > 0),
    restart_policy            TEXT NOT NULL DEFAULT 'on-failure' CHECK (restart_policy IN ('always', 'on-failure', 'never')),
    desired_state             TEXT NOT NULL DEFAULT 'stopped' CHECK (desired_state IN ('running', 'stopped')),
    active_deployment_id      TEXT,
    auto_deploy               INTEGER NOT NULL DEFAULT 0 CHECK (auto_deploy IN (0, 1)),
    keep_releases             INTEGER NOT NULL DEFAULT 3 CHECK (keep_releases >= 1),
    created_at                TEXT NOT NULL,
    updated_at                TEXT NOT NULL
);

CREATE TABLE deployments (
    id             TEXT PRIMARY KEY,
    app_id         TEXT NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    sequence_num   INTEGER NOT NULL,
    commit_sha     TEXT NOT NULL DEFAULT '',
    commit_message TEXT NOT NULL DEFAULT '',
    trigger_type   TEXT NOT NULL CHECK (trigger_type IN ('manual', 'webhook', 'rollback')),
    status         TEXT NOT NULL CHECK (status IN (
                       'queued', 'preparing', 'cloning', 'installing', 'building',
                       'starting', 'checking_health', 'promoting', 'succeeded',
                       'failed', 'cancelled', 'rolling_back', 'rolled_back'
                   )),
    release_dir    TEXT NOT NULL DEFAULT '',
    assigned_port  INTEGER NOT NULL DEFAULT 0,
    error_message  TEXT NOT NULL DEFAULT '',
    log_path       TEXT NOT NULL DEFAULT '',
    started_at     TEXT,
    finished_at    TEXT,
    created_at     TEXT NOT NULL,
    UNIQUE (app_id, sequence_num)
);

CREATE INDEX idx_deployments_app_created ON deployments(app_id, created_at DESC);
CREATE INDEX idx_deployments_status ON deployments(status);

CREATE TABLE audit_events (
    id            TEXT PRIMARY KEY,
    actor         TEXT NOT NULL,
    action        TEXT NOT NULL,
    resource_type TEXT NOT NULL,
    resource_id   TEXT NOT NULL DEFAULT '',
    outcome       TEXT NOT NULL CHECK (outcome IN ('success', 'failure')),
    metadata_json TEXT NOT NULL DEFAULT '{}',
    created_at    TEXT NOT NULL
);

CREATE INDEX idx_audit_events_created ON audit_events(created_at DESC);
CREATE INDEX idx_audit_events_resource ON audit_events(resource_type, resource_id);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS audit_events;
DROP TABLE IF EXISTS deployments;
DROP TABLE IF EXISTS applications;
DROP TABLE IF EXISTS system_settings;
-- +goose StatementEnd
