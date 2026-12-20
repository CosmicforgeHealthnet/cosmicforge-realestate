-- The caller sets search_path to the sole inspected schema. Extension members
-- belong to the extension version, not to the application's own function set.
WITH ns AS (SELECT current_schema()::regnamespace AS n),
rels AS (
 SELECT c.* FROM pg_class c,ns WHERE c.relnamespace=ns.n
 AND c.relkind IN ('r','p','v','m','S','f')
 AND NOT EXISTS (SELECT FROM pg_depend d WHERE d.classid='pg_class'::regclass
                 AND d.objid=c.oid AND d.deptype='e')
), entries AS (
 SELECT 'relation' AS kind,c.relname::text AS name,
  jsonb_strip_nulls(jsonb_build_object(
   'kind',c.relkind,'persistence',c.relpersistence,'rls',c.relrowsecurity,'force_rls',c.relforcerowsecurity,
   'view',CASE WHEN c.relkind IN ('m','v') THEN pg_get_viewdef(c.oid,false) END,
   'partition',pg_get_partkeydef(c.oid),'bounds',pg_get_expr(c.relpartbound,c.oid),
   'parents',(SELECT jsonb_agg(i.inhparent::regclass::text ORDER BY i.inhseqno) FROM pg_inherits i WHERE i.inhrelid=c.oid),
   'columns',(SELECT jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
      'name',a.attname,'type',format_type(a.atttypid,a.atttypmod),
      'required',a.attnotnull,'identity',nullif(a.attidentity,''),
      'generated',nullif(a.attgenerated,''),'collation',CASE WHEN a.attcollation<>0 THEN a.attcollation::regcollation::text END,
      'default',pg_get_expr(ad.adbin,ad.adrelid))) ORDER BY a.attnum)
     FROM pg_attribute a LEFT JOIN pg_attrdef ad ON ad.adrelid=a.attrelid AND ad.adnum=a.attnum
     WHERE a.attrelid=c.oid AND a.attnum>0 AND NOT a.attisdropped),
   'constraints',(SELECT jsonb_object_agg(k.conname,jsonb_build_object(
      'type',k.contype,'valid',k.convalidated,'definition',pg_get_constraintdef(k.oid,k.contype='c')))
     FROM pg_constraint k WHERE k.conrelid=c.oid),
   'indexes',(SELECT jsonb_object_agg(i.indexrelid::regclass::text,jsonb_build_object(
      'definition',pg_get_indexdef(i.indexrelid),'valid',i.indisvalid,'ready',i.indisready))
     FROM pg_index i WHERE i.indrelid=c.oid),
   'triggers',(SELECT jsonb_object_agg(t.tgname,jsonb_build_object(
      'definition',pg_get_triggerdef(t.oid,false),'enabled',t.tgenabled))
     FROM pg_trigger t WHERE t.tgrelid=c.oid AND NOT t.tgisinternal),
   'sequence',(SELECT jsonb_build_object('type',seqtypid::regtype::text,
      'start',seqstart,'increment',seqincrement,'min',seqmin,'max',seqmax,'cache',seqcache,'cycle',seqcycle,
      'owned_by',(SELECT d.refobjid::regclass::text||'.'||a.attname FROM pg_depend d
       JOIN pg_attribute a ON a.attrelid=d.refobjid AND a.attnum=d.refobjsubid
       WHERE d.classid='pg_class'::regclass AND d.objid=c.oid AND d.deptype IN ('a','i')))
      FROM pg_sequence WHERE seqrelid=c.oid)
  )) AS detail FROM rels c
 UNION ALL
 SELECT 'type',t.typname,jsonb_strip_nulls(jsonb_build_object('kind',t.typtype,
    'base',CASE WHEN t.typtype='d' THEN format_type(t.typbasetype,t.typtypmod) END,
    'constraints',(SELECT jsonb_object_agg(k.conname,pg_get_constraintdef(k.oid,false))
                   FROM pg_constraint k WHERE k.contypid=t.oid),
    'labels',(SELECT jsonb_agg(e.enumlabel ORDER BY e.enumsortorder) FROM pg_enum e WHERE e.enumtypid=t.oid)))
 FROM pg_type t,ns WHERE t.typnamespace=ns.n AND t.typtype IN ('d','e')
 UNION ALL
 SELECT 'function',p.oid::regprocedure::text,to_jsonb(pg_get_functiondef(p.oid))
 FROM pg_proc p,ns WHERE p.pronamespace=ns.n AND p.prokind IN ('f','p')
 AND NOT EXISTS(SELECT FROM pg_depend d WHERE d.classid='pg_proc'::regclass AND d.objid=p.oid AND d.deptype='e')
 UNION ALL
 SELECT 'extension',e.extname,to_jsonb(e.extversion)
 FROM pg_extension e,ns WHERE e.extnamespace=ns.n
)
SELECT json_build_array(kind,name,detail) FROM entries ORDER BY kind,name;
