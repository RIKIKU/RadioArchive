-- Features being tried out (SPEC.md R143-R143f; issue #274, ADR 0082): one
-- "Who can see this?" setting for each, as PagerArchive has. The features
-- themselves are declared in the code (internal/features); these tables
-- hold only what an admin chose. Nothing here is shared with PagerArchive,
-- which keeps its own in its own database.
--
-- Both tables are new and empty, so this is instant on any archive.
--
-- 00037: the next free number on main.

-- +goose Up

-- Who can see a feature: Off, Admins, Chosen testers or Everyone. No row:
-- the feature's starting choice, from its declaration. A row whose feature
-- isn't declared any more is deleted when the API starts. Who changed it,
-- from what and when is in the audit log.
CREATE TABLE feature_access (
    feature    text        PRIMARY KEY CHECK (feature <> ''),
    access     text        NOT NULL CHECK (access IN ('off', 'admins', 'testers', 'everyone')),
    changed_at timestamptz NOT NULL DEFAULT now()
);

-- The accounts chosen to try each feature. Admins always count among them,
-- and aren't listed here unless chosen. Kept whatever the choice above, so
-- going from Chosen testers to Admins and back keeps them. Deleting an
-- account takes it off (the foreign key).
CREATE TABLE feature_testers (
    feature  text        NOT NULL CHECK (feature <> ''),
    issuer   text        NOT NULL,
    subject  text        NOT NULL,
    added_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (feature, issuer, subject),
    FOREIGN KEY (issuer, subject) REFERENCES accounts (issuer, subject) ON DELETE CASCADE
);
CREATE INDEX feature_testers_account_idx ON feature_testers (issuer, subject);

-- An account disabled drops out, however that happened, and isn't a tester
-- again if it's enabled: someone has to choose it.
-- +goose StatementBegin
CREATE FUNCTION feature_testers_drop_disabled() RETURNS trigger
    LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM feature_testers WHERE issuer = NEW.issuer AND subject = NEW.subject;
    RETURN NULL;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER feature_testers_drop_disabled AFTER UPDATE OF status ON accounts
    FOR EACH ROW WHEN (NEW.status <> 'active') EXECUTE FUNCTION feature_testers_drop_disabled();

-- A feature's setting and its testers are in the audit log, as every admin
-- change is.
ALTER TABLE audit_log DROP CONSTRAINT audit_log_kind_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_kind_check
    CHECK (kind IN ('system', 'talkgroup', 'unit', 'alias_request', 'group', 'tag', 'regions', 'attachment',
                    'recorder', 'retention', 'account', 'audit', 'feature'));

-- +goose Down
ALTER TABLE audit_log DISABLE TRIGGER audit_log_no_change;
DELETE FROM audit_log WHERE kind = 'feature';
ALTER TABLE audit_log ENABLE TRIGGER audit_log_no_change;
ALTER TABLE audit_log DROP CONSTRAINT audit_log_kind_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_kind_check
    CHECK (kind IN ('system', 'talkgroup', 'unit', 'alias_request', 'group', 'tag', 'regions', 'attachment',
                    'recorder', 'retention', 'account', 'audit'));
DROP TRIGGER IF EXISTS feature_testers_drop_disabled ON accounts;
DROP FUNCTION IF EXISTS feature_testers_drop_disabled();
DROP TABLE IF EXISTS feature_testers;
DROP TABLE IF EXISTS feature_access;
