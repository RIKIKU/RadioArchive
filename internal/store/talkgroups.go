package store

import "slices"

// The names a talkgroup, tag, group or system may give its alert (SPEC.md
// R22, section 13; ADR 0006). Migration 00007's checks list the same names.
// They're names, not sounds: the sounds ship with the frontend. An LED
// colour is a preset's name, none or #rrggbb (package led, ADR 0062;
// migration 00032's checks).
//
// A setting left unset (NULL) is taken from the talkgroup's tag, then its
// groups, then its system. NoSetting stops there: no alert, or no colour.
var Alerts = []string{NoSetting, "beep", "chime", "pip", "tone"}

// NoSetting is an alert or LED colour of "none", which isn't taken from
// anywhere else.
const NoSetting = "none"

// IsAlert says whether s names an alert.
func IsAlert(s string) bool { return slices.Contains(Alerts, s) }

// MaxDelayMinutes is the longest delay a talkgroup may have (R23): a day.
const MaxDelayMinutes = 1440
