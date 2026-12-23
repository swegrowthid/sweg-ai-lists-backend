-- +goose Up
-- Public application tables must not be readable or writable through the
-- Supabase anon and authenticated PostgREST roles. The backend connects as
-- the table owner, which bypasses RLS, so no policies are needed.
ALTER TABLE users ENABLE ROW LEVEL SECURITY;
ALTER TABLE refresh_tokens ENABLE ROW LEVEL SECURITY;
ALTER TABLE categories ENABLE ROW LEVEL SECURITY;
ALTER TABLE posts ENABLE ROW LEVEL SECURITY;
ALTER TABLE post_categories ENABLE ROW LEVEL SECURITY;
ALTER TABLE post_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE news ENABLE ROW LEVEL SECURITY;
ALTER TABLE wanted_posts ENABLE ROW LEVEL SECURITY;
ALTER TABLE magic_links ENABLE ROW LEVEL SECURITY;
ALTER TABLE tool_votes ENABLE ROW LEVEL SECURITY;
ALTER TABLE user_identities ENABLE ROW LEVEL SECURITY;
ALTER TABLE tools ENABLE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
DECLARE
  app_table text;
BEGIN
  FOREACH app_table IN ARRAY ARRAY[
    'users',
    'refresh_tokens',
    'categories',
    'posts',
    'post_categories',
    'post_items',
    'news',
    'wanted_posts',
    'magic_links',
    'tool_votes',
    'user_identities',
    'tools'
  ] LOOP
    EXECUTE format('REVOKE ALL ON TABLE public.%I FROM PUBLIC', app_table);
    IF to_regrole('anon') IS NOT NULL THEN
      EXECUTE format('REVOKE ALL ON TABLE public.%I FROM anon', app_table);
    END IF;
    IF to_regrole('authenticated') IS NOT NULL THEN
      EXECUTE format('REVOKE ALL ON TABLE public.%I FROM authenticated', app_table);
    END IF;
  END LOOP;

  IF to_regclass('public.goose_db_version') IS NOT NULL THEN
    EXECUTE 'ALTER TABLE public.goose_db_version ENABLE ROW LEVEL SECURITY';
    EXECUTE 'REVOKE ALL ON TABLE public.goose_db_version FROM PUBLIC';
    IF to_regrole('anon') IS NOT NULL THEN
      EXECUTE 'REVOKE ALL ON TABLE public.goose_db_version FROM anon';
    END IF;
    IF to_regrole('authenticated') IS NOT NULL THEN
      EXECUTE 'REVOKE ALL ON TABLE public.goose_db_version FROM authenticated';
    END IF;
  END IF;

  IF to_regrole('anon') IS NOT NULL THEN
    EXECUTE 'REVOKE ALL ON FUNCTION public.set_updated_at() FROM anon';
    EXECUTE 'REVOKE ALL ON FUNCTION public.categories_depth_guard() FROM anon';
  END IF;
  IF to_regrole('authenticated') IS NOT NULL THEN
    EXECUTE 'REVOKE ALL ON FUNCTION public.set_updated_at() FROM authenticated';
    EXECUTE 'REVOKE ALL ON FUNCTION public.categories_depth_guard() FROM authenticated';
  END IF;
END $$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION public.set_updated_at() FROM PUBLIC;
REVOKE ALL ON FUNCTION public.categories_depth_guard() FROM PUBLIC;

-- +goose Down
ALTER TABLE users DISABLE ROW LEVEL SECURITY;
ALTER TABLE refresh_tokens DISABLE ROW LEVEL SECURITY;
ALTER TABLE categories DISABLE ROW LEVEL SECURITY;
ALTER TABLE posts DISABLE ROW LEVEL SECURITY;
ALTER TABLE post_categories DISABLE ROW LEVEL SECURITY;
ALTER TABLE post_items DISABLE ROW LEVEL SECURITY;
ALTER TABLE news DISABLE ROW LEVEL SECURITY;
ALTER TABLE wanted_posts DISABLE ROW LEVEL SECURITY;
ALTER TABLE magic_links DISABLE ROW LEVEL SECURITY;
ALTER TABLE tool_votes DISABLE ROW LEVEL SECURITY;
ALTER TABLE user_identities DISABLE ROW LEVEL SECURITY;
ALTER TABLE tools DISABLE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
BEGIN
  IF to_regclass('public.goose_db_version') IS NOT NULL THEN
    EXECUTE 'ALTER TABLE public.goose_db_version DISABLE ROW LEVEL SECURITY';
  END IF;
END $$;
-- +goose StatementEnd
