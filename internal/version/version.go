// Package version is the version of the API and the recorder client, which
// are released together, and the rule for when a recorder client is out
// of date (SPEC.md R6).
package version

import (
	"fmt"
	"strconv"
	"strings"
)

// Version is set at build time with -ldflags "-X .../internal/version.Version=..."
// for a release.
var Version = "0.1.0-dev"

// Semver is a version's major, minor and patch numbers. A pre-release or
// build suffix (-dev, +abc) is ignored: it never changes whether a client
// is accepted.
type Semver struct{ Major, Minor, Patch int }

func (v Semver) String() string { return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch) }

// Parse reads MAJOR.MINOR.PATCH, with an optional leading "v" and an
// optional -pre-release or +build suffix.
func Parse(s string) (Semver, error) {
	core := strings.TrimPrefix(s, "v")
	if i := strings.IndexAny(core, "-+"); i >= 0 {
		core = core[:i]
	}
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return Semver{}, fmt.Errorf("version %q is not MAJOR.MINOR.PATCH", s)
	}
	var n [3]int
	for i, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil || v < 0 || p == "" || (len(p) > 1 && p[0] == '0') {
			return Semver{}, fmt.Errorf("version %q is not MAJOR.MINOR.PATCH", s)
		}
		n[i] = v
	}
	return Semver{n[0], n[1], n[2]}, nil
}

// Support is how a server treats a recorder client's version. Never a
// refusal: a server accepts every client whose protocol it speaks (R6,
// amended 2026-12-11).
type Support int

const (
	// Current: the server's minor version or newer.
	Current Support = iota
	// OutOfDate: behind the server's minor version, or a version that
	// can't be read. Accepted, and flagged on the Recorders page, in the
	// metrics and by an alert.
	OutOfDate
)

func (s Support) String() string {
	return [...]string{"current", "out_of_date"}[s]
}

// Check applies R6: a client behind the server's minor version is out of
// date, and is still accepted. Patch versions never matter. A client newer
// than the server, in any part, is current, since both ends ignore what
// they don't know (ADR 0002). A client whose version can't be parsed is out
// of date, so someone looks at it. Compatibility rests on the protocol
// header alone, which the server checks separately.
//
// Until 2026-12-11 a client more than one minor version behind was refused
// as too old. A server upgraded two minors past its recorder's client then
// refused the client's live connection and uploads, and no call was
// recorded for about 11 hours, though nothing on the wire had changed.
func Check(client, server string) Support {
	s, err := Parse(server)
	if err != nil {
		return OutOfDate
	}
	c, err := Parse(client)
	if err != nil {
		return OutOfDate
	}
	if c.Major > s.Major || (c.Major == s.Major && c.Minor >= s.Minor) {
		return Current
	}
	return OutOfDate
}
