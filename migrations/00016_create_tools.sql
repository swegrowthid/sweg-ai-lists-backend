-- +goose Up
CREATE TABLE tools (
  id            TEXT NOT NULL,
  category      TEXT NOT NULL,
  position      INTEGER NOT NULL,
  name          TEXT NOT NULL,
  website       TEXT NOT NULL DEFAULT '',
  website_label TEXT NOT NULL DEFAULT '',
  status        TEXT NOT NULL DEFAULT 'unknown',
  updated       TEXT NOT NULL DEFAULT '',
  top_up        BOOLEAN,
  subscribe     BOOLEAN,
  min_spend     TEXT NOT NULL DEFAULT '',
  ai_features   TEXT[],
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),

  CONSTRAINT tools_pkey PRIMARY KEY (id),
  CONSTRAINT tools_id_check CHECK (
    char_length(id) BETWEEN 3 AND 32
    AND id ~ '^[A-Z]+-[0-9]+$'
  ),
  CONSTRAINT tools_category_check CHECK (
    category IN ('providers', 'coding-agents', 'ade')
  ),
  CONSTRAINT tools_position_check CHECK (position >= 0),
  CONSTRAINT tools_name_nonempty CHECK (btrim(name) <> '')
);

CREATE INDEX idx_tools_category_position ON tools (category, position);
CREATE INDEX idx_tools_position ON tools (position);

-- +goose StatementBegin
CREATE TRIGGER trg_tools_updated_at
BEFORE UPDATE ON tools
FOR EACH ROW EXECUTE FUNCTION set_updated_at();
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER IF EXISTS trg_tools_updated_at ON tools;
DROP INDEX IF EXISTS idx_tools_position;
DROP INDEX IF EXISTS idx_tools_category_position;
DROP TABLE IF EXISTS tools;
