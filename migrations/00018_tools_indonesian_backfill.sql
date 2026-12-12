-- +goose Up
-- Re-audit 2026-12-12: 13 more tools carry explicit Indonesian evidence on
-- their own legal/about pages (PT legal name, "Dibuat di Indonesia", or a
-- +62 contact). Seed the curated flag for them; the daily sync still never
-- carries or overwrites this column.
UPDATE tools SET is_indonesian_creator = true WHERE id IN (
  'P-067', 'P-068', 'P-070', 'P-071', 'P-074', 'P-099', 'P-100', 'P-103',
  'P-113', 'P-119', 'P-124', 'P-153', 'P-184'
);

-- +goose Down
UPDATE tools SET is_indonesian_creator = false WHERE id IN (
  'P-067', 'P-068', 'P-070', 'P-071', 'P-074', 'P-099', 'P-100', 'P-103',
  'P-113', 'P-119', 'P-124', 'P-153', 'P-184'
);
