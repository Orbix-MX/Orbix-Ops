-- +goose Up
-- Replace only the constrained column. Dropping the parent table would cascade to releases.
-- The copy fails atomically on downgrade while any Node application remains.
ALTER TABLE applications ADD COLUMN runtime_next TEXT NOT NULL DEFAULT 'auto'
    CHECK (runtime_next IN ('auto', 'python', 'go', 'node'));
UPDATE applications SET runtime_next = runtime_type;
ALTER TABLE applications DROP COLUMN runtime_type;
ALTER TABLE applications RENAME COLUMN runtime_next TO runtime_type;

-- +goose Down
-- Replace only the constrained column. Dropping the parent table would cascade to releases.
-- The copy fails atomically on downgrade while any Node application remains.
ALTER TABLE applications ADD COLUMN runtime_next TEXT NOT NULL DEFAULT 'auto'
    CHECK (runtime_next IN ('auto', 'python', 'go'));
UPDATE applications SET runtime_next = runtime_type;
ALTER TABLE applications DROP COLUMN runtime_type;
ALTER TABLE applications RENAME COLUMN runtime_next TO runtime_type;
