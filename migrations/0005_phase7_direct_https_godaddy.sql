-- +goose Up
-- +goose StatementBegin

ALTER TABLE application_domains ADD COLUMN expose_mode TEXT NOT NULL DEFAULT 'cloudflare_tunnel';
ALTER TABLE application_domains ADD COLUMN dns_provider TEXT NOT NULL DEFAULT '';
ALTER TABLE application_domains ADD COLUMN public_ip TEXT NOT NULL DEFAULT '';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- SQLite down migration intentionally non-destructive for added columns.
SELECT 1;
-- +goose StatementEnd
