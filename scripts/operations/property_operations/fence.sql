-- Disposable target only. The real release fence has to cover gateway,
-- consumers and all callbacks as well as privileged maintenance paths.
CREATE SCHEMA po_fence;
REVOKE ALL ON SCHEMA po_fence FROM PUBLIC;
CREATE TABLE po_fence.owner (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    active boolean NOT NULL DEFAULT false,
    dirty boolean NOT NULL DEFAULT false
);
INSERT INTO po_fence.owner DEFAULT VALUES;
CREATE FUNCTION po_fence.capture() RETURNS trigger LANGUAGE plpgsql
SECURITY DEFINER SET search_path=pg_catalog AS $fn$
DECLARE allowed boolean;
BEGIN
  SELECT active INTO STRICT allowed FROM po_fence.owner FOR UPDATE;
  IF NOT allowed THEN
    RAISE EXCEPTION 'target frozen' USING ERRCODE='42501';
  END IF;
  UPDATE po_fence.owner SET dirty=true WHERE NOT dirty;
  RETURN NULL;
END
$fn$;
-- An AFTER ROW trigger protects the marker in the same commit, including
-- rollbacks. No runtime login owns a table or can disable these triggers.
DO $guard$
DECLARE obj record;
BEGIN
  FOR obj IN SELECT schemaname,tablename FROM pg_tables
             WHERE schemaname IN ('po_owner','po_business','public','property_operations')
             AND tablename <> 'goose_db_version'
  LOOP
    EXECUTE format('CREATE TRIGGER rehearsal_fence AFTER INSERT OR UPDATE OR DELETE ON %I.%I
                    FOR EACH ROW EXECUTE FUNCTION po_fence.capture()',obj.schemaname,obj.tablename);
  END LOOP;
END
$guard$;
