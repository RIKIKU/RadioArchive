package features

import (
	"context"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"time"
)

// A speaker's link (ADR 0082). A speaker fetches the stream's URL by itself,
// with no cookie or sign-in, so while Play on a speaker isn't for everyone
// the link carries its own proof that someone it's open to made it: a token
// naming their account and when it expires, signed with a key only the
// server has. The stream checks it once, as it opens, so a speaker that's
// playing is never cut off; a speaker that reconnects opens it again.

// LinkParam is the token's name in a stream's URL.
const LinkParam = "token"

// LinkLife is how long a link works: long enough for a speaker left
// playing over a weekend to reconnect after its network drops, or for a
// link copied into a player's own app to work for a week; short enough
// that a link that's got about stops by itself. The account it names is
// checked as well, each time the stream opens, so a tester taken off, or
// an account disabled or deleted, has none from then.
const LinkLife = 7 * 24 * time.Hour

// linkKeyInfo names the key's use in HKDF. Changing it stops every link.
const linkKeyInfo = "radioarchive speaker links v1"

// macLen is the signature's length kept in the link: 128 bits.
const macLen = 16

// Links signs and checks speakers' links.
type Links struct {
	key  []byte
	now  func() time.Time
	life time.Duration
}

// NewLinks derives the links' key from secret, the OIDC client secret, as
// the sign-in cookie's is (ADR 0009): a key of its own would be one more
// secret for the operator to keep, and HKDF keeps the two uses apart.
// Rotating the client secret stops every link given out; a listener's page
// asks for a new one when it next opens. now is the clock, nil time.Now.
func NewLinks(secret []byte, now func() time.Time) (*Links, error) {
	if len(secret) < 16 {
		return nil, errors.New("the OIDC client secret is too short to derive a link key from (at least 16 bytes)")
	}
	key, err := hkdf.Key(sha256.New, secret, nil, linkKeyInfo, 32)
	if err != nil {
		return nil, err
	}
	if now == nil {
		now = time.Now
	}
	return &Links{key: key, now: now, life: LinkLife}, nil
}

// sign is the signature of a feature's token body: the feature's key is
// signed in, so a token for one feature opens no other.
func (l *Links) sign(key string, body []byte) []byte {
	m := hmac.New(sha256.New, l.key)
	m.Write([]byte(key))
	m.Write([]byte{0})
	m.Write(body)
	return m.Sum(nil)[:macLen]
}

// Issue is a token for a feature's link, naming the account subject, and
// when it stops working. It reads nothing: the caller has checked the
// feature is open to the account.
func (l *Links) Issue(key, subject string) (string, time.Time) {
	expires := l.now().Add(l.life).Truncate(time.Second)
	body := binary.BigEndian.AppendUint64(nil, uint64(expires.Unix()))
	body = append(body, subject...)
	return base64.RawURLEncoding.EncodeToString(append(body, l.sign(key, body)...)), expires
}

// Check is the account a feature's token names, if it's one Issue gave for
// that feature and it hasn't expired.
func (l *Links) Check(key, token string) (string, bool) {
	if l == nil || token == "" || len(token) > 1024 {
		return "", false
	}
	b, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(b) <= 8+macLen {
		return "", false
	}
	body, mac := b[:len(b)-macLen], b[len(b)-macLen:]
	if !hmac.Equal(mac, l.sign(key, body)) {
		return "", false
	}
	if expires := time.Unix(int64(binary.BigEndian.Uint64(body[:8])), 0); !l.now().Before(expires) {
		return "", false
	}
	return string(body[8:]), true
}

// LinkOpen says whether a feature's link may open now: anyone's while the
// feature is for everyone, token or none; otherwise only one whose token
// Links gave for it, unexpired, naming an account the feature is open to
// now. It never fails: unreadable, it's Off. It reads the token and
// nothing else of the request.
func (g *Gate) LinkOpen(ctx context.Context, key, token string) bool {
	if g == nil {
		return false
	}
	a := g.Access(ctx, key)
	if a == Everyone {
		return true
	}
	if a == Off || g.Links == nil {
		return false
	}
	subject, ok := g.Links.Check(key, token)
	return ok && g.openAccount(ctx, key, a, subject)
}

// StreamAllowed is LinkOpen for the speaker stream (server.StreamGate).
func (g *Gate) StreamAllowed(ctx context.Context, token string) bool {
	return g.LinkOpen(ctx, Speaker, token)
}

// LinkFor is a token for a feature's link for who, and when it expires: ""
// while the feature is for everyone, whose links need none. ok is false
// when the feature isn't open to who, or no link can be given.
func (g *Gate) LinkFor(ctx context.Context, key string, who Who) (token string, expires time.Time, ok bool) {
	if g == nil {
		return "", time.Time{}, false
	}
	a := g.Access(ctx, key)
	if a == Everyone {
		return "", time.Time{}, true
	}
	if g.Links == nil || !g.OpenAt(ctx, key, a, who) {
		return "", time.Time{}, false
	}
	token, expires = g.Links.Issue(key, who.Subject)
	return token, expires, true
}
