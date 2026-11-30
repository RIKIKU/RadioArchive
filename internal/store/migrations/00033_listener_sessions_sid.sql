-- Each listener session keeps the Authentik session it signed in from: the
-- ID token's sid (ADR 0066). OIDC back-channel logout names that session
-- when it ends in Authentik (a sign-out from either app, a revoked session),
-- and only the radio's sessions with that sid end. NULL for a session that
-- signed in before this column, or whose ID token had no sid: a logout
-- token naming the account alone still ends those.

-- +goose Up
ALTER TABLE listener_sessions ADD COLUMN authentik_sid text CHECK (authentik_sid <> '');
-- Ending one Authentik session's radio sessions.
CREATE INDEX listener_sessions_sid_idx ON listener_sessions (issuer, subject, authentik_sid)
    WHERE authentik_sid IS NOT NULL;

-- +goose Down
DROP INDEX listener_sessions_sid_idx;
ALTER TABLE listener_sessions DROP COLUMN authentik_sid;
