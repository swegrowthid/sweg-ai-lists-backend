-- +goose Up
-- Indonesian creator flag is curated in the database and seeded once here;
-- the daily markdown sync never carries or overwrites it.
ALTER TABLE tools ADD COLUMN is_indonesian_creator BOOLEAN NOT NULL DEFAULT false;

CREATE INDEX idx_tools_indonesian_creator ON tools (position) WHERE is_indonesian_creator;

UPDATE tools SET is_indonesian_creator = true WHERE id IN (
  'P-066', 'P-072', 'P-102', 'P-105', 'P-106', 'P-111', 'P-115', 'P-121',
  'P-129', 'P-130', 'P-138', 'P-146', 'P-160', 'CA-051', 'ADE-041'
);

-- +goose Down
DROP INDEX IF EXISTS idx_tools_indonesian_creator;
ALTER TABLE tools DROP COLUMN IF EXISTS is_indonesian_creator;
