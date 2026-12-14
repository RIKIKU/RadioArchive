-- The audit log is kept at most 730 days (security review, 2026-12-14;
-- ADR 0032): the privacy policy says "up to 2 years", and the setting
-- reached 3,650. audit_log_retention_days() now reads 30 to 730
-- (retention.MinAuditDays to MaxAuditDays), else 730 (DefaultAuditDays),
-- so a longer period saved before reads as 730 at once, and the API, the
-- prune and the trigger still agree. A saved period over 730 is also set to
-- 730, so the setting says what's in force.
--
-- 00035: the next free number on main.

-- +goose Up
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION audit_log_retention_days() RETURNS integer LANGUAGE sql STABLE AS $$
    SELECT COALESCE((SELECT v FROM (SELECT CASE WHEN value ~ '^[0-9]{1,5}$' THEN value::integer END AS v
                                    FROM settings WHERE key = 'audit_retention_days') s
                     WHERE v BETWEEN 30 AND 730), 730)
$$;
-- +goose StatementEnd
UPDATE settings SET value = '730'
WHERE key = 'audit_retention_days' AND CASE WHEN value ~ '^[0-9]{1,5}$' THEN value::integer > 730 ELSE false END;

-- +goose Down
-- A period over 730 days, saved before, stays 730.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION audit_log_retention_days() RETURNS integer LANGUAGE sql STABLE AS $$
    SELECT COALESCE((SELECT v FROM (SELECT CASE WHEN value ~ '^[0-9]{1,5}$' THEN value::integer END AS v
                                    FROM settings WHERE key = 'audit_retention_days') s
                     WHERE v BETWEEN 30 AND 3650), 730)
$$;
-- +goose StatementEnd
