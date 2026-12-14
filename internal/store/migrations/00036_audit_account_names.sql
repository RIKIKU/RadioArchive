-- An account entry never holds the name or email of the account it's
-- about (security review, 2026-12-14; ADR 0080). A deletion removes both
-- within 30 days, as the privacy policy says, and the audit log keeps
-- entries up to 730 days, so the store stopped writing them: an account's
-- entries are named when read, from the account as it is then, or "deleted
-- user" once it's gone (store.AuditEntries). The deletion's own entry
-- keeps the role, status, sessions and saved profile, labelled "deleted
-- user".
--
-- This takes them out of the entries already written: each account
-- entry's label is cleared ("deleted user" for a deletion), and a
-- deletion's "name" and "email" fields are dropped from its changes,
-- keeping the others in their order. The table refuses UPDATE (00023,
-- 00026), so its trigger is off for this one statement and on again in the
-- same transaction, as 00026's Down does; nothing in the API can do the
-- same. Nothing else in the log changes: the admins who made changes are
-- still named in their own entries (ADR 0029).
--
-- Down changes nothing: what was removed isn't kept anywhere to put back.
--
-- 00036: the next free number on main.

-- +goose Up
ALTER TABLE audit_log DISABLE TRIGGER audit_log_no_change;
UPDATE audit_log
SET label = CASE WHEN action = 'deleted' THEN 'deleted user' ELSE '' END,
    changes = CASE WHEN action = 'deleted'
                   THEN COALESCE((SELECT jsonb_agg(c ORDER BY o)
                                  FROM jsonb_array_elements(changes) WITH ORDINALITY AS x (c, o)
                                  WHERE c->>'field' NOT IN ('name', 'email')), '[]'::jsonb)
                   ELSE changes END
WHERE kind = 'account';
ALTER TABLE audit_log ENABLE TRIGGER audit_log_no_change;

-- +goose Down
SELECT 1;
