-- An LED colour may be any #rrggbb as well as one of the 8 preset names or
-- 'none' (owner, 2026-11-29; issue #196, ADR 0062). Stored in lower case,
-- as package led's Parse gives it; what each look and theme draws is worked
-- out from it, so nothing else is stored. Existing values are all names,
-- and keep working.

-- +goose Up
ALTER TABLE talkgroups DROP CONSTRAINT talkgroups_led_colour_check,
    ADD CONSTRAINT talkgroups_led_colour_check CHECK (led_colour IN ('none', 'red', 'orange', 'yellow', 'green',
        'cyan', 'blue', 'purple', 'pink') OR led_colour ~ '^#[0-9a-f]{6}$');
ALTER TABLE tags DROP CONSTRAINT tags_led_colour_check,
    ADD CONSTRAINT tags_led_colour_check CHECK (led_colour IN ('none', 'red', 'orange', 'yellow', 'green',
        'cyan', 'blue', 'purple', 'pink') OR led_colour ~ '^#[0-9a-f]{6}$');
ALTER TABLE groups DROP CONSTRAINT groups_led_colour_check,
    ADD CONSTRAINT groups_led_colour_check CHECK (led_colour IN ('none', 'red', 'orange', 'yellow', 'green',
        'cyan', 'blue', 'purple', 'pink') OR led_colour ~ '^#[0-9a-f]{6}$');
ALTER TABLE systems DROP CONSTRAINT systems_led_colour_check,
    ADD CONSTRAINT systems_led_colour_check CHECK (led_colour IN ('none', 'red', 'orange', 'yellow', 'green',
        'cyan', 'blue', 'purple', 'pink') OR led_colour ~ '^#[0-9a-f]{6}$');

-- +goose Down
-- A hex colour has no name to go back to: it's unset, so the talkgroup
-- takes its tag's, groups' or system's again.
UPDATE talkgroups SET led_colour = NULL WHERE led_colour LIKE '#%';
UPDATE tags SET led_colour = NULL WHERE led_colour LIKE '#%';
UPDATE groups SET led_colour = NULL WHERE led_colour LIKE '#%';
UPDATE systems SET led_colour = NULL WHERE led_colour LIKE '#%';
ALTER TABLE talkgroups DROP CONSTRAINT talkgroups_led_colour_check,
    ADD CONSTRAINT talkgroups_led_colour_check CHECK (led_colour IN ('none', 'red', 'orange', 'yellow', 'green',
        'cyan', 'blue', 'purple', 'pink'));
ALTER TABLE tags DROP CONSTRAINT tags_led_colour_check,
    ADD CONSTRAINT tags_led_colour_check CHECK (led_colour IN ('none', 'red', 'orange', 'yellow', 'green',
        'cyan', 'blue', 'purple', 'pink'));
ALTER TABLE groups DROP CONSTRAINT groups_led_colour_check,
    ADD CONSTRAINT groups_led_colour_check CHECK (led_colour IN ('none', 'red', 'orange', 'yellow', 'green',
        'cyan', 'blue', 'purple', 'pink'));
ALTER TABLE systems DROP CONSTRAINT systems_led_colour_check,
    ADD CONSTRAINT systems_led_colour_check CHECK (led_colour IN ('none', 'red', 'orange', 'yellow', 'green',
        'cyan', 'blue', 'purple', 'pink'));
