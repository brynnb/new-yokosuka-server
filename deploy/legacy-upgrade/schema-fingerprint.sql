WITH objects AS (
  SELECT 'column' AS kind, c.relname || '.' || a.attname AS name,
    concat_ws('|', a.attnum, format_type(a.atttypid,a.atttypmod), a.attnotnull,
      a.attidentity, pg_get_expr(d.adbin,d.adrelid)) AS definition
  FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
  JOIN pg_attribute a ON a.attrelid=c.oid AND a.attnum>0 AND NOT a.attisdropped
  LEFT JOIN pg_attrdef d ON d.adrelid=c.oid AND d.adnum=a.attnum
  WHERE n.nspname='public' AND c.relkind IN ('r','p','v','m') AND c.relname<>'schema_migrations'
  UNION ALL
  SELECT 'constraint', c.relname || '.' || con.conname, pg_get_constraintdef(con.oid)
  FROM pg_constraint con JOIN pg_class c ON c.oid=con.conrelid
  WHERE c.relnamespace='public'::regnamespace AND c.relname<>'schema_migrations'
  UNION ALL
  SELECT 'index', indexname, indexdef FROM pg_indexes
  WHERE schemaname='public' AND tablename<>'schema_migrations'
  UNION ALL
  SELECT 'function', p.proname || '(' || pg_get_function_identity_arguments(p.oid) || ')', pg_get_functiondef(p.oid)
  FROM pg_proc p WHERE p.pronamespace='public'::regnamespace AND p.prokind='f'
  UNION ALL
  SELECT 'trigger', c.relname || '.' || t.tgname, pg_get_triggerdef(t.oid)
  FROM pg_trigger t JOIN pg_class c ON c.oid=t.tgrelid
  WHERE c.relnamespace='public'::regnamespace AND NOT t.tgisinternal
)
SELECT md5(string_agg(kind || ':' || name || ':' || definition, E'\n' ORDER BY kind,name)) FROM objects;
