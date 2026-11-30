package account

import (
	"github.com/RIKIKU/RadioArchive/internal/store"
)

// Beside PagerArchive (R103, R107; ADR 0066), the radio is for
// PagerArchive's users: a radio account comes only from a PagerArchive
// invitation, which puts the user in PagerArchive's users' group, and the
// radio's blueprint maps that membership into the boolean claim
// pagerarchive_user, in the ID token and the access tokens of all three of
// the radio's clients. Radio admins are always admitted, with or without
// it (owner, 2026-11-30), so a group change never locks an admin out and
// the operator's account keeps working. So the check runs after the
// account's row is read, and a refused sign-in is never given a row.
//
// Standalone (PAGERARCHIVE_URL unset), the claim isn't read at all, and
// listeners enrol themselves as ever (LISTENER_SIGNUP).

// signInNotPagerArchive is where a refused browser sign-in ends up: the
// Listen page, which says the radio here is for PagerArchive's users.
const signInNotPagerArchive = "/?signin=not_pagerarchive"

// admits says whether someone whose token says claim, with the account row
// acc (nil for none), may use the radio: always standalone; beside
// PagerArchive, a radio admin's account, or a token whose
// pagerarchive_user is true. A token with no claim at all is refused (it
// fails closed), and the first one logs, once a process, that the
// blueprint's mapping is missing.
func (s *Service) admits(claim *bool, acc *store.Account) bool {
	if !s.cfg.PagerArchiveOnly {
		return true
	}
	// The role alone: a disabled admin is admitted here and refused as
	// disabled after, as anyone disabled is.
	if acc != nil && acc.Role == store.RoleAdmin {
		return true
	}
	if claim == nil {
		s.noClaim.Do(func() {
			s.cfg.Log.Warn("account: a token had no pagerarchive_user claim, so only radio admins can sign in: " +
				"apply the radio's blueprint (radioarchive.yaml), whose radioarchive-pagerarchive-user mapping adds it to all three of its providers (ADR 0066)")
		})
		return false
	}
	return *claim
}
