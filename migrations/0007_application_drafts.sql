-- +goose Up
-- +goose StatementBegin

ALTER TABLE applications ADD COLUMN is_draft INTEGER NOT NULL DEFAULT 0 CHECK (is_draft IN (0, 1));

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- SQLite down migration intentionally non-destructive for added columns.
SELECT 1;
-- +goose StatementEnd
