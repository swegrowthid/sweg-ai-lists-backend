-- +goose Up
-- Personal AI Agents (PA, personalagents.md) is the fourth catalog category.
-- Widen the category CHECK so the sync can store personal-agents rows.
ALTER TABLE tools DROP CONSTRAINT tools_category_check;
ALTER TABLE tools ADD CONSTRAINT tools_category_check CHECK (
  category IN ('providers', 'coding-agents', 'ade', 'personal-agents')
);

-- +goose Down
-- The narrowed CHECK rejects personal-agents rows, so remove them first. Votes
-- on those ids would be orphaned because tool_votes has no FK to tools.
DELETE FROM tool_votes WHERE tool_id LIKE 'PA-%';
DELETE FROM tools WHERE category = 'personal-agents';
ALTER TABLE tools DROP CONSTRAINT tools_category_check;
ALTER TABLE tools ADD CONSTRAINT tools_category_check CHECK (
  category IN ('providers', 'coding-agents', 'ade')
);
