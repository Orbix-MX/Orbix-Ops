-- +goose Up
-- JSON array of repo-relative path patterns. Empty array = every push to the branch deploys.
ALTER TABLE applications ADD COLUMN watch_paths TEXT NOT NULL DEFAULT '[]';

-- +goose Down
ALTER TABLE applications DROP COLUMN watch_paths;
