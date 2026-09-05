\set ON_ERROR_STOP on
BEGIN;
SET LOCAL lock_timeout = '10s';
SET LOCAL statement_timeout = '5min';
SELECT pg_advisory_xact_lock(7219042501);
-- Stop the old application first. Locks also prevent accidental concurrent writes.
LOCK TABLE __LOCK_TABLES__ IN ACCESS EXCLUSIVE MODE;

CREATE FUNCTION pg_temp.schema_fingerprint() RETURNS text LANGUAGE sql SET search_path = public, pg_catalog AS $fingerprint$
__FINGERPRINT_SQL__
$fingerprint$;

DO $guard$
DECLARE versions text[];
BEGIN
  SELECT array_agg(version ORDER BY version) INTO versions FROM public.schema_migrations;
  IF versions IS DISTINCT FROM ARRAY[
    '001_initial.sql','002_npc_runtime.sql','003_bcrypt_password_hashes.sql',
    '004_vending_purchases.sql','005_character_dialogue_state.sql','006_chat_messages.sql',
    '007_arcade_high_scores.sql','008_arcade_high_score_characters.sql',
    '009_arcade_machine_ids.sql','010_default_hp_100.sql','011_starting_yen_2000.sql'
  ]::text[] THEN
    RAISE EXCEPTION 'Unsupported migration history (or already upgraded); no changes applied';
  END IF;
  IF pg_temp.schema_fingerprint() <> '__LEGACY_FINGERPRINT__' THEN
    RAISE EXCEPTION 'Legacy schema differs from the rehearsed schema; no changes applied';
  END IF;
  IF EXISTS (SELECT 1 FROM public.characters WHERE current_hp>100) THEN
    RAISE EXCEPTION 'Character HP exceeds the new default maximum; requires explicit review, not clamping';
  END IF;
END;
$guard$;

CREATE TEMP TABLE preserved_rows (name text PRIMARY KEY, row_count bigint, fingerprint text) ON COMMIT DROP;
CREATE TEMP TABLE preserved_sequences (name text PRIMARY KEY, value bigint, called boolean) ON COMMIT DROP;
DO $snapshot$
DECLARE t record; total bigint; digest text; seq_value bigint; seq_called boolean;
BEGIN
  FOR t IN SELECT tablename AS name FROM pg_tables WHERE schemaname='public' ORDER BY tablename LOOP
    EXECUTE format('SELECT count(*), md5(coalesce(string_agg(to_jsonb(r)::text, E''\n'' ORDER BY to_jsonb(r)::text),'''')) FROM public.%I r',t.name) INTO total,digest;
    INSERT INTO preserved_rows VALUES(t.name,total,digest);
  END LOOP;
  FOR t IN SELECT sequencename AS name FROM pg_sequences WHERE schemaname='public' LOOP
    EXECUTE format('SELECT last_value,is_called FROM public.%I',t.name) INTO seq_value,seq_called;
    INSERT INTO preserved_sequences VALUES(t.name,seq_value,seq_called);
  END LOOP;
END;
$snapshot$;

ALTER TABLE public.accounts ADD COLUMN role text NOT NULL DEFAULT 'member'
  CONSTRAINT accounts_role_check CHECK (role IN ('member','moderator','admin'));
ALTER TABLE public.characters ADD COLUMN max_hp integer NOT NULL DEFAULT 100
  CONSTRAINT characters_max_hp_positive CHECK (max_hp>0);
ALTER TABLE public.characters ADD CONSTRAINT characters_current_hp_within_max CHECK (current_hp<=max_hp);
