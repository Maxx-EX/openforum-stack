-- Audit log is append-only: the hash chain is worthless if rows can be edited.
CREATE OR REPLACE FUNCTION openforum_audit_no_mutation() RETURNS trigger AS $$
BEGIN
  RAISE EXCEPTION 'audit_logs is append-only (attempted %)', TG_OP;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_audit_no_update ON audit_logs;
CREATE TRIGGER trg_audit_no_update
  BEFORE UPDATE OR DELETE ON audit_logs
  FOR EACH ROW EXECUTE FUNCTION openforum_audit_no_mutation();

-- Role grants: the application role may only insert and select.
-- (Adjust the role name to match OF_DB_USER.)
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'openforum') THEN
    REVOKE UPDATE, DELETE ON audit_logs FROM openforum;
    GRANT INSERT, SELECT ON audit_logs TO openforum;
  END IF;
END;
$$;
