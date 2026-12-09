-- +goose Up
-- +goose StatementBegin

CREATE TABLE application_env_vars (
    id               TEXT PRIMARY KEY,
    app_id           TEXT NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    key              TEXT NOT NULL,
    value_plain      TEXT NOT NULL DEFAULT '',
    value_ciphertext BLOB,
    value_nonce      BLOB,
    is_secret        INTEGER NOT NULL DEFAULT 0 CHECK (is_secret IN (0, 1)),
    key_version      INTEGER NOT NULL DEFAULT 1,
    updated_at       TEXT NOT NULL,
    UNIQUE (app_id, key)
);

CREATE INDEX idx_app_env_vars_app ON application_env_vars(app_id);

CREATE TABLE secrets (
    id               TEXT PRIMARY KEY,
    name             TEXT NOT NULL UNIQUE,
    scope            TEXT NOT NULL DEFAULT 'system',
    value_ciphertext BLOB NOT NULL,
    value_nonce      BLOB NOT NULL,
    key_version      INTEGER NOT NULL DEFAULT 1,
    created_at       TEXT NOT NULL,
    updated_at       TEXT NOT NULL
);

CREATE TABLE process_instances (
    id                      TEXT PRIMARY KEY,
    app_id                  TEXT NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    deployment_id           TEXT NOT NULL REFERENCES deployments(id) ON DELETE CASCADE,
    pid                     INTEGER NOT NULL DEFAULT 0,
    port                    INTEGER NOT NULL DEFAULT 0,
    status                  TEXT NOT NULL CHECK (status IN ('starting', 'running', 'stopping', 'stopped', 'crashed')),
    restart_count           INTEGER NOT NULL DEFAULT 0,
    started_at              TEXT NOT NULL,
    stopped_at              TEXT,
    last_health_status      TEXT NOT NULL DEFAULT 'unknown',
    last_health_checked_at  TEXT
);

CREATE INDEX idx_process_instances_app ON process_instances(app_id, started_at DESC);
CREATE INDEX idx_process_instances_status ON process_instances(status);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS process_instances;
DROP TABLE IF EXISTS secrets;
DROP TABLE IF EXISTS application_env_vars;
-- +goose StatementEnd
