-- +goose Up
-- +goose StatementBegin

CREATE TABLE application_domains (
    id                   TEXT PRIMARY KEY,
    app_id               TEXT NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    hostname             TEXT NOT NULL UNIQUE,
    cloudflare_zone_id   TEXT NOT NULL DEFAULT '',
    cloudflare_record_id TEXT NOT NULL DEFAULT '',
    tunnel_route_status  TEXT NOT NULL DEFAULT 'pending' CHECK (tunnel_route_status IN ('pending', 'active', 'local_only', 'error')),
    tls_verified         INTEGER NOT NULL DEFAULT 0 CHECK (tls_verified IN (0, 1)),
    last_error           TEXT NOT NULL DEFAULT '',
    created_at           TEXT NOT NULL,
    updated_at           TEXT NOT NULL
);

CREATE INDEX idx_app_domains_app ON application_domains(app_id);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS application_domains;
-- +goose StatementEnd
