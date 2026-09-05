SET LOCAL client_min_messages = notice;
DO $verify$
DECLARE t record; total bigint; digest text; excluded text[]; seq_value bigint; seq_called boolean;
BEGIN
  IF pg_temp.schema_fingerprint() <> '__TARGET_FINGERPRINT__' THEN
    RAISE EXCEPTION 'Upgraded schema does not match the baseline; rolling back';
  END IF;
  FOR t IN SELECT * FROM preserved_rows LOOP
    excluded := CASE t.name WHEN 'accounts' THEN ARRAY['role'] WHEN 'characters' THEN ARRAY['max_hp'] ELSE ARRAY[]::text[] END;
    EXECUTE format('SELECT count(*), md5(coalesce(string_agg((to_jsonb(r)-$1)::text, E''\n'' ORDER BY (to_jsonb(r)-$1)::text),'''')) FROM public.%I r',t.name)
      INTO total,digest USING excluded;
    IF total<>t.row_count OR digest<>t.fingerprint THEN
      RAISE EXCEPTION 'Existing data changed in table %; rolling back',t.name;
    END IF;
  END LOOP;
  FOR t IN SELECT * FROM preserved_sequences LOOP
    EXECUTE format('SELECT last_value,is_called FROM public.%I',t.name) INTO seq_value,seq_called;
    IF seq_value<>t.value OR seq_called<>t.called THEN
      RAISE EXCEPTION 'Existing identity sequence % changed; rolling back',t.name;
    END IF;
  END LOOP;
  RAISE NOTICE 'All existing table rows and identity sequences preserved; schema matches baseline';
END;
$verify$;

-- Retain the original history, and acknowledge the now-equivalent baseline.
-- Future startup skips the fresh-install baseline and runs only forward changes.
INSERT INTO public.schema_migrations(version) VALUES ('001_baseline.sql');
COMMIT;
