-- +goose Up
-- +goose StatementBegin

ALTER TABLE applications ADD COLUMN source_type TEXT NOT NULL DEFAULT 'git';
ALTER TABLE applications ADD COLUMN local_path TEXT NOT NULL DEFAULT '';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- SQLite down migration intentionally non-destructive for added columns.
SELECT 1;
-- +goose StatementEnd
