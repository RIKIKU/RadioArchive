-- Call artwork (SPEC.md R118-R123; issue #195, ADR 0061): a picture for
-- each call, on the phone's media card and the now-playing display.
--
--  1. artwork: the images admins upload, for a talkgroup or a group (an
--     agency's logo), after the server has decoded them and drawn them
--     again as a square PNG or JPEG of at most 1,024 px (internal/artwork).
--     Kept by the SHA-256 of their bytes, so the same picture is kept once
--     and its ID is its version. They're the deployment's, never the
--     code's: a logo is its owner's trademark and this repo is public.
--     Small (2 MB at most each), so they live here, are backed up with the
--     setup (R89) and need no volume or object store (section 7).
--  2. regions: the places a talkgroup can name, from a GeoJSON the admin
--     uploads (a fire service's districts, say), by name, each with its
--     outline already simplified for drawing: a MultiPolygon's
--     coordinates in longitude and latitude. The server draws a region's
--     map from them; no tile or map service is reached.
--  3. region_map: the regions' one row of settings: the data's credit
--     (its licence's attribution, shown where the map is) and the
--     regions' version, a fingerprint of their names and outlines, which
--     the map pictures' URLs carry.
--
-- A talkgroup names one region and at most one picture of its own; a
-- group has at most one picture. Which picture a call gets is the gate's
-- rule (internal/gate): the talkgroup's own, else its region's map, else
-- its first group's that has one, else a tile of its group's initials.
--
-- 00031: the next free number on main.

-- +goose Up
CREATE TABLE artwork (
    id           text PRIMARY KEY CHECK (id ~ '^[0-9a-f]{64}$'),
    content_type text NOT NULL CHECK (content_type IN ('image/png', 'image/jpeg')),
    size         integer NOT NULL CHECK (size BETWEEN 16 AND 1024),
    data         bytea NOT NULL CHECK (octet_length(data) BETWEEN 1 AND 2097152),
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE regions (
    name     text PRIMARY KEY CHECK (length(name) BETWEEN 1 AND 100 AND name = btrim(name)),
    geometry jsonb NOT NULL CHECK (jsonb_typeof(geometry) = 'array')
);

CREATE TABLE region_map (
    one        boolean PRIMARY KEY DEFAULT true CHECK (one),
    credit     text NOT NULL DEFAULT '' CHECK (length(credit) <= 300),
    version    text NOT NULL DEFAULT '',
    updated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO region_map (one) VALUES (true);

-- A region that goes (a new upload without it) leaves its talkgroups with
-- none; one renamed by hand keeps them.
ALTER TABLE talkgroups
    ADD COLUMN artwork text REFERENCES artwork (id),
    ADD COLUMN region text REFERENCES regions (name) ON UPDATE CASCADE ON DELETE SET NULL;
ALTER TABLE groups ADD COLUMN artwork text REFERENCES artwork (id);

CREATE INDEX talkgroups_artwork ON talkgroups (artwork) WHERE artwork IS NOT NULL;
CREATE INDEX talkgroups_region ON talkgroups (region) WHERE region IS NOT NULL;
CREATE INDEX groups_artwork ON groups (artwork) WHERE artwork IS NOT NULL;

-- The catalogue reads them through the view, at the end of its columns.
CREATE OR REPLACE VIEW public_talkgroups AS
SELECT system_id, talkgroup_id, label, name, tag_id, delay_minutes, alert, led_colour,
       sort_order, fireground_channel, always_show, artwork, region
FROM talkgroups
WHERE call_state(system_id, talkgroup_id, '{}'::integer[]) = 'public';

-- The pictures' URLs change with the regions, so changing them moves the
-- catalogue's generation (00007), as any change to the setup does.
CREATE CONSTRAINT TRIGGER regions_catalogue AFTER INSERT OR UPDATE OR DELETE ON regions
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION bump_catalogue_generation();
CREATE CONSTRAINT TRIGGER region_map_catalogue AFTER INSERT OR UPDATE OR DELETE ON region_map
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION bump_catalogue_generation();

-- The regions' upload is in the audit log, as one change.
ALTER TABLE audit_log DROP CONSTRAINT audit_log_kind_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_kind_check
    CHECK (kind IN ('system', 'talkgroup', 'unit', 'group', 'tag', 'regions', 'attachment',
                    'recorder', 'retention', 'account', 'audit'));

-- +goose Down
ALTER TABLE audit_log DISABLE TRIGGER audit_log_no_change;
DELETE FROM audit_log WHERE kind = 'regions';
ALTER TABLE audit_log ENABLE TRIGGER audit_log_no_change;
ALTER TABLE audit_log DROP CONSTRAINT audit_log_kind_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_kind_check
    CHECK (kind IN ('system', 'talkgroup', 'unit', 'group', 'tag', 'attachment',
                    'recorder', 'retention', 'account', 'audit'));
DROP TRIGGER region_map_catalogue ON region_map;
DROP TRIGGER regions_catalogue ON regions;
DROP VIEW public_talkgroups;
CREATE VIEW public_talkgroups AS
SELECT system_id, talkgroup_id, label, name, tag_id, delay_minutes, alert, led_colour,
       sort_order, fireground_channel, always_show
FROM talkgroups
WHERE call_state(system_id, talkgroup_id, '{}'::integer[]) = 'public';
DROP INDEX groups_artwork;
DROP INDEX talkgroups_region;
DROP INDEX talkgroups_artwork;
ALTER TABLE groups DROP COLUMN artwork;
ALTER TABLE talkgroups DROP COLUMN region, DROP COLUMN artwork;
DROP TABLE region_map;
DROP TABLE regions;
DROP TABLE artwork;
