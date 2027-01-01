-- +goose Up
-- The public Wanted feature is removed. Existing bookmarks are discarded.
DROP TABLE IF EXISTS wanted_posts;

-- +goose Down
-- Restore the empty table shape and the security state from migration 00019.
-- Deleted bookmark rows cannot be restored.
CREATE TABLE wanted_posts (
  post_id UUID NOT NULL PRIMARY KEY REFERENCES posts(id) ON DELETE CASCADE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_wanted_posts_created_at ON wanted_posts (created_at DESC, post_id);

ALTER TABLE wanted_posts ENABLE ROW LEVEL SECURITY;
REVOKE ALL ON TABLE public.wanted_posts FROM PUBLIC;

-- +goose StatementBegin
DO $$
BEGIN
  IF to_regrole('anon') IS NOT NULL THEN
    EXECUTE 'REVOKE ALL ON TABLE public.wanted_posts FROM anon';
  END IF;
  IF to_regrole('authenticated') IS NOT NULL THEN
    EXECUTE 'REVOKE ALL ON TABLE public.wanted_posts FROM authenticated';
  END IF;
END $$;
-- +goose StatementEnd
