-- SMTP secrets are encrypted by the startup migration before HTTP is served.
CREATE TABLE tenant_smtp_config (
 tenant_id UUID PRIMARY KEY REFERENCES tenants(id),
 revision BIGINT NOT NULL CHECK(revision>=1),
 config JSONB NOT NULL,
 password_ciphertext BYTEA NOT NULL,
 legacy_ciphertext BYTEA,
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE smtp_test_operations (
 tenant_id UUID NOT NULL REFERENCES tenants(id), operation_id UUID NOT NULL,
 actor_id UUID NOT NULL, command_hash TEXT NOT NULL,
 result JSONB NOT NULL, finished BOOLEAN NOT NULL DEFAULT false,
 PRIMARY KEY(tenant_id,operation_id)
);
CREATE FUNCTION guard_smtp_test_operation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='DELETE' OR OLD.finished OR NEW.tenant_id<>OLD.tenant_id OR NEW.operation_id<>OLD.operation_id OR NEW.actor_id<>OLD.actor_id OR NEW.command_hash<>OLD.command_hash THEN
  RAISE EXCEPTION 'SMTP operation is immutable';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER smtp_test_operation_immutable BEFORE UPDATE OR DELETE ON smtp_test_operations FOR EACH ROW EXECUTE FUNCTION guard_smtp_test_operation();
CREATE FUNCTION reject_plaintext_smtp_config() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.key='email.smtp' THEN RAISE EXCEPTION 'Use encrypted tenant SMTP configuration'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER tenant_smtp_plaintext_guard BEFORE INSERT OR UPDATE ON tenant_config FOR EACH ROW EXECUTE FUNCTION reject_plaintext_smtp_config();
