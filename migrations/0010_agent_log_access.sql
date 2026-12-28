-- +goose Up
ALTER TABLE applications ADD COLUMN agent_log_access INTEGER NOT NULL DEFAULT 0 CHECK (agent_log_access IN (0,1));

-- +goose Down
ALTER TABLE applications DROP COLUMN agent_log_access;
