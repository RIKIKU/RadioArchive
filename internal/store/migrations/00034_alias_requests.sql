-- Alias requests and each unit's alias history (SPEC.md R131-R136; issue
-- #205, ADR 0077), as PagerArchive's M6 keeps them for capcodes: a
-- signed-in listener asks for a radio's alias to be added, changed or
-- deleted, an admin approves or rejects it with feedback, and every change
-- to a radio's alias, whoever made it, is one history entry.
--
-- A request is about one radio of one system (a unit of its own, R26):
-- never a range, which admins alone manage. People are named by the OIDC
-- issuer and subject they sign in with, as accounts are (00020), with no
-- foreign key: an account deleted later is "deleted user", and its
-- requests stay, as PagerArchive keeps them. A reviewer's and a history
-- entry's admin are kept by name and email too, as the audit log keeps
-- them (00023).
--
-- 00034: the next free number on main.

-- +goose Up
CREATE TABLE alias_requests (
    id                bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind              text   NOT NULL CHECK (kind IN ('add', 'change', 'delete')),
    system_id         bigint NOT NULL REFERENCES systems (id) ON DELETE CASCADE,
    unit              bigint NOT NULL CHECK (unit > 0),
    -- add and change: the alias asked for.
    alias             text CHECK (length(alias) BETWEEN 1 AND 100 AND strpos(alias, ';') = 0),
    -- change and delete: the radio's alias when the request was made or
    -- last edited, so a request still reads well once its unit is gone.
    alias_was         text,
    note              text CHECK (length(note) BETWEEN 1 AND 500),
    -- The radio's latest history entry when the request was made or last
    -- edited (0: none); a newer one means "changed since requested".
    base_change       bigint NOT NULL DEFAULT 0,
    status            text   NOT NULL DEFAULT 'waiting'
                      CHECK (status IN ('waiting', 'approved', 'rejected', 'withdrawn', 'unit_deleted')),
    feedback          text CHECK (length(feedback) BETWEEN 1 AND 500),
    requester_issuer  text   NOT NULL,
    requester_subject text   NOT NULL,
    reviewer_issuer   text,
    reviewer_subject  text,
    reviewer_name     text,
    reviewer_email    text,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    closed_at         timestamptz,
    CHECK (kind = 'delete' OR alias IS NOT NULL),
    CHECK (kind <> 'delete' OR alias IS NULL),
    CHECK (kind = 'add' OR alias_was IS NOT NULL),
    CHECK ((status = 'rejected') = (feedback IS NOT NULL)),
    CHECK ((status = 'waiting') = (closed_at IS NULL))
);
-- One waiting request per person per radio (R133): a second is refused,
-- and they edit the one they have.
CREATE UNIQUE INDEX alias_requests_one_waiting_idx
    ON alias_requests (requester_issuer, requester_subject, system_id, unit) WHERE status = 'waiting';
-- The waiting ones, for the review page and the admin menu's count.
CREATE INDEX alias_requests_waiting_idx ON alias_requests (id) WHERE status = 'waiting';
CREATE INDEX alias_requests_requester_idx ON alias_requests (requester_issuer, requester_subject, id);
CREATE INDEX alias_requests_unit_idx ON alias_requests (system_id, unit);

-- Every change to a radio's own alias (R135), whoever made it: an admin in
-- the browser or the module, the setup import, or an approved request. No
-- foreign key to units or systems on purpose: the history outlives the
-- unit, and is kept with no time limit, unlike the audit log (R54). Identity IDs are
-- never reused, so "newer than base_change" is exact.
CREATE TABLE alias_changes (
    id                bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    system_id         bigint NOT NULL,
    unit              bigint NOT NULL,
    action            text   NOT NULL CHECK (action IN ('created', 'changed', 'deleted')),
    alias_before      text,
    alias_after       text,
    via               text   NOT NULL,
    admin_issuer      text   NOT NULL,
    admin_subject     text   NOT NULL,
    admin_name        text   NOT NULL DEFAULT '',
    admin_email       text   NOT NULL DEFAULT '',
    request_id        bigint REFERENCES alias_requests (id) ON DELETE SET NULL,
    requester_issuer  text,
    requester_subject text,
    at                timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX alias_changes_unit_idx ON alias_changes (system_id, unit, id);

-- An alias request's review is in the audit log (R54): approving or
-- rejecting one is an admin's change, as every one is.
ALTER TABLE audit_log DROP CONSTRAINT audit_log_kind_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_kind_check
    CHECK (kind IN ('system', 'talkgroup', 'unit', 'alias_request', 'group', 'tag', 'regions', 'attachment',
                    'recorder', 'retention', 'account', 'audit'));

-- +goose Down
ALTER TABLE audit_log DISABLE TRIGGER audit_log_no_change;
DELETE FROM audit_log WHERE kind = 'alias_request';
ALTER TABLE audit_log ENABLE TRIGGER audit_log_no_change;
ALTER TABLE audit_log DROP CONSTRAINT audit_log_kind_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_kind_check
    CHECK (kind IN ('system', 'talkgroup', 'unit', 'group', 'tag', 'regions', 'attachment',
                    'recorder', 'retention', 'account', 'audit'));
DROP TABLE alias_changes;
DROP TABLE alias_requests;
