package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/RIKIKU/RadioArchive/internal/store/db"
)

// Alias requests (SPEC.md R131-R136; issue #205, ADR 0077), as
// PagerArchive's M6 has them for capcodes: a signed-in listener asks for a
// radio's alias to be added, changed or deleted; an admin approves it,
// which applies it exactly as asked in one audited transaction, or rejects
// it with feedback; the listener follows it in My requests. Every change
// to a radio's own alias is a history entry (Audit.unitHistory), which
// admins alone see. Nothing here logs: aliases, notes and feedback are
// names, which no log line carries (A32).

// Request kinds and statuses.
const (
	RequestAdd    = "add"
	RequestChange = "change"
	RequestDelete = "delete"

	RequestWaiting     = "waiting"
	RequestApproved    = "approved"
	RequestRejected    = "rejected"
	RequestWithdrawn   = "withdrawn"
	RequestUnitDeleted = "unit_deleted"
)

// Limits of a request (R133).
const (
	// MaxRequestAlias is the longest alias asked for, in bytes, as a
	// unit's alias may be (R26).
	MaxRequestAlias = 100
	// MaxRequestText is the longest note or feedback, in characters.
	MaxRequestText = 500
	// MaxWaitingRequests is how many requests one person may have waiting.
	MaxWaitingRequests = 20
	// closedShown is how many closed requests the review page lists.
	closedShown = 100
	// mineShown is how many of their own requests a person is shown.
	mineShown = 500
)

// RefusalKind is why a request, or its review, was refused.
type RefusalKind int

const (
	// RefusedInvalid: what was sent isn't a request (an alias too long, a
	// kind there isn't). 422.
	RefusedInvalid RefusalKind = iota
	// RefusedConflict: it's at odds with the radio or the person's other
	// requests as they are now. 409.
	RefusedConflict
	// RefusedNotFound: no such request of theirs, or no such system. 404.
	RefusedNotFound
)

// Refusal is a request, an edit or a review refused, with what to say.
type Refusal struct {
	Kind    RefusalKind
	Code    string
	Message string
}

func (r *Refusal) Error() string { return r.Code + ": " + r.Message }

func refuse(kind RefusalKind, code, format string, a ...any) error {
	return &Refusal{Kind: kind, Code: code, Message: fmt.Sprintf(format, a...)}
}

// Person is who asks: the issuer and subject they sign in with.
type Person struct {
	Issuer, Subject string
}

// RequestInput is a request as it's made or edited.
type RequestInput struct {
	Kind     string
	SystemID int64
	Unit     int64
	// Alias is the alias asked for (add and change), as typed: leading
	// and trailing spaces are taken off.
	Alias string
	// Note is for the admins, optional.
	Note string
}

// AliasRequest is one request as people are shown it.
type AliasRequest struct {
	ID          int64
	Kind        string
	SystemID    int64
	SystemLabel string
	SystemName  string
	Unit        int64
	// Alias is the alias asked for (add and change).
	Alias *string
	// AliasWas is the radio's alias when it was asked (change, delete).
	AliasWas *string
	Note     *string
	Status   string
	Feedback *string
	// Current is the radio's own alias now; nil when it has no unit of
	// its own. "" is a unit with none.
	Current *string
	// ChangedSince: the radio's alias has changed since the request was
	// made or last edited (a change or a deletion's).
	ChangedSince bool
	// NowAliasedAs: an add whose radio has since gained an alias of its
	// own, which can't be approved.
	NowAliasedAs string
	Requester    Person
	// RequesterName and RequesterEmail are as the account has them now;
	// nil for an account since deleted.
	RequesterName, RequesterEmail *string
	ReviewerName, ReviewerEmail   *string
	CreatedAt, UpdatedAt          time.Time
	ClosedAt                      *time.Time
}

// AliasChange is one entry of a radio's alias history.
type AliasChange struct {
	ID          int64
	Action      string
	AliasBefore *string
	AliasAfter  *string
	Via         string
	AdminName   string
	AdminEmail  string
	RequestID   *int64
	// Requested says it was an approved request; RequesterName and
	// RequesterEmail nil then means an account since deleted.
	Requested                     bool
	RequesterName, RequesterEmail *string
	At                            time.Time
}

// UnitRecord is a unit as the audit log records it, the admin API's shape
// without its times (server.Unit.audited), so an approval's entry reads as
// an admin's own.
type UnitRecord struct {
	SystemID int64  `json:"system_id"`
	From     int64  `json:"from"`
	To       int64  `json:"to"`
	Alias    string `json:"alias"`
}

// RequestedAlias is an alias as asked for, checked (R133): spaces round it
// taken off, then 1 to 100 bytes, no control characters, no ";" (as every
// unit's alias, R26), and not starting with "=", "+", "-" or "@", which a
// spreadsheet would run as a formula.
func RequestedAlias(s string) (string, error) {
	s = strings.TrimSpace(s)
	switch {
	case s == "":
		return "", refuse(RefusedInvalid, "invalid_alias", "Give the alias.")
	case len(s) > MaxRequestAlias:
		return "", refuse(RefusedInvalid, "invalid_alias", "Keep the alias to %d characters.", MaxRequestAlias)
	case strings.ContainsFunc(s, unicode.IsControl):
		return "", refuse(RefusedInvalid, "invalid_alias", "An alias can't hold control characters.")
	case strings.ContainsRune(s, ';'):
		return "", refuse(RefusedInvalid, "invalid_alias", `An alias can't hold ";".`)
	case strings.ContainsRune("=+-@", rune(s[0])):
		return "", refuse(RefusedInvalid, "invalid_alias", `An alias can't start with "=", "+", "-" or "@".`)
	}
	return s, nil
}

// requestText is a note or feedback, checked: spaces round it taken off,
// at most 500 characters, no control characters but line breaks and tabs.
// "" is none.
func requestText(field, s string) (string, error) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > MaxRequestText {
		return "", refuse(RefusedInvalid, "invalid_"+field, "Keep the %s to %d characters.", field, MaxRequestText)
	}
	if strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' }) {
		return "", refuse(RefusedInvalid, "invalid_"+field, "The %s can't hold control characters.", field)
	}
	return s, nil
}

func textOrNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// radioKey is a radio's audit thing, "1/5001", which its changes lock.
func radioKey(sys, unit int64) string {
	return strconv.FormatInt(sys, 10) + "/" + strconv.FormatInt(unit, 10)
}

// ownUnit is the radio's own unit, nil for none.
func ownUnit(ctx context.Context, q *db.Queries, sys, unit int64) (*db.Unit, error) {
	u, err := q.GetUnit(ctx, db.GetUnitParams{SystemID: sys, FirstID: unit, LastID: unit})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// checked is a request's fields once its kind's rules hold against the
// radio as it is now (R132, R133): its alias and note, the radio's alias
// now (for a change or deletion) and its latest history entry.
type checked struct {
	alias, note *string
	aliasWas    *string
	base        int64
}

// check holds a request to its kind's rules against the radio now, in the
// transaction that writes it, with the radio's changes locked.
func check(ctx context.Context, q *db.Queries, in RequestInput) (checked, error) {
	var out checked
	note, err := requestText("note", in.Note)
	if err != nil {
		return out, err
	}
	out.note = textOrNil(note)
	if in.Kind != RequestDelete {
		a, err := RequestedAlias(in.Alias)
		if err != nil {
			return out, err
		}
		out.alias = &a
	}
	if err := q.LockAuditThing(ctx, db.LockAuditThingParams{Kind: AuditUnit, Thing: radioKey(in.SystemID, in.Unit)}); err != nil {
		return out, err
	}
	if _, err := q.GetSystem(ctx, in.SystemID); errors.Is(err, pgx.ErrNoRows) {
		return out, refuse(RefusedNotFound, "unit_not_found", "There's no such unit.")
	} else if err != nil {
		return out, err
	}
	own, err := ownUnit(ctx, q, in.SystemID, in.Unit)
	if err != nil {
		return out, err
	}
	has := own != nil && own.Alias != ""
	switch in.Kind {
	case RequestAdd:
		if has {
			return out, refuse(RefusedConflict, "unit_has_alias", "%d already has the alias “%s”. Request a change to it instead.", in.Unit, own.Alias)
		}
	case RequestChange, RequestDelete:
		if !has {
			return out, refuse(RefusedConflict, "unit_has_no_alias", "%d has no alias to change. Request one for it instead.", in.Unit)
		}
		if in.Kind == RequestChange && *out.alias == own.Alias {
			return out, refuse(RefusedConflict, "alias_unchanged", "“%s” is its alias already.", own.Alias)
		}
		was := own.Alias
		out.aliasWas = &was
	default:
		return out, refuse(RefusedInvalid, "invalid_kind", "A request is an add, a change or a delete.")
	}
	out.base, err = q.LatestAliasChange(ctx, db.LatestAliasChangeParams{SystemID: in.SystemID, Unit: in.Unit})
	return out, err
}

// SubmitAliasRequest makes a request as by (R132): checked against the
// radio as it is now, and against by's other requests: one waiting per
// radio, MaxWaitingRequests in all (R133). Whether the radio is one
// listeners may be shown (R32) is the caller's to check first. It returns
// the request's ID. by's submissions run one at a time (their advisory
// lock, taken first), so two at once for different radios can't both pass
// the count (security review, 2026-12-14).
func (s *Store) SubmitAliasRequest(ctx context.Context, by Person, in RequestInput) (int64, error) {
	if by.Subject == "" || in.SystemID <= 0 || in.Unit <= 0 {
		return 0, refuse(RefusedNotFound, "unit_not_found", "There's no such unit.")
	}
	var id int64
	err := s.inTx(ctx, func(q *db.Queries) error {
		if err := q.LockAliasRequester(ctx, db.LockAliasRequesterParams{Issuer: by.Issuer, Subject: by.Subject}); err != nil {
			return err
		}
		c, err := check(ctx, q, in)
		if err != nil {
			return err
		}
		n, err := q.CountWaitingAliasRequestsBy(ctx, db.CountWaitingAliasRequestsByParams{Issuer: by.Issuer, Subject: by.Subject})
		if err != nil {
			return err
		}
		if n >= MaxWaitingRequests {
			return refuse(RefusedConflict, "too_many_requests",
				"You have %d requests waiting, the most there can be. Wait for an admin to review them, or withdraw one.", n)
		}
		id, err = q.InsertAliasRequest(ctx, db.InsertAliasRequestParams{Kind: in.Kind, SystemID: in.SystemID, Unit: in.Unit,
			Alias: c.alias, AliasWas: c.aliasWas, Note: c.note, BaseChange: c.base, RequesterIssuer: by.Issuer, RequesterSubject: by.Subject})
		return err
	})
	if code, constraint := pgErrCode(err); code == "23505" && constraint == "alias_requests_one_waiting_idx" {
		return 0, refuse(RefusedConflict, "request_waiting", "You already have a request waiting for %d. Edit that one instead.", in.Unit)
	}
	return id, requestErr("make the request", err)
}

// mine locks by's waiting request id for a change of their own.
func mine(ctx context.Context, q *db.Queries, by Person, id int64) (db.LockAliasRequestRow, error) {
	r, err := q.LockAliasRequest(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (r.RequesterIssuer != by.Issuer || r.RequesterSubject != by.Subject)) {
		return r, refuse(RefusedNotFound, "request_not_found", "You have no such request.")
	}
	if err != nil {
		return r, err
	}
	if r.Status != RequestWaiting {
		return r, refuse(RefusedConflict, "request_closed", "That request isn't waiting any more, so it can't be changed.")
	}
	return r, nil
}

// EditAliasRequest changes by's waiting request: its alias (not for a
// deletion) and note, checked again against the radio as it is now, which
// it records as seen (R134).
func (s *Store) EditAliasRequest(ctx context.Context, by Person, id int64, alias, note string) error {
	err := s.inTx(ctx, func(q *db.Queries) error {
		r, err := mine(ctx, q, by, id)
		if err != nil {
			return err
		}
		c, err := check(ctx, q, RequestInput{Kind: r.Kind, SystemID: r.SystemID, Unit: r.Unit, Alias: alias, Note: note})
		if err != nil {
			return err
		}
		return q.UpdateAliasRequest(ctx, db.UpdateAliasRequestParams{ID: id, Alias: c.alias, Note: c.note, AliasWas: c.aliasWas, BaseChange: c.base})
	})
	return requestErr("edit the request", err)
}

// WithdrawAliasRequest withdraws by's waiting request (R134).
func (s *Store) WithdrawAliasRequest(ctx context.Context, by Person, id int64) error {
	err := s.inTx(ctx, func(q *db.Queries) error {
		if _, err := mine(ctx, q, by, id); err != nil {
			return err
		}
		return q.CloseAliasRequest(ctx, db.CloseAliasRequestParams{ID: id, Status: RequestWithdrawn})
	})
	return requestErr("withdraw the request", err)
}

func requestOf(r db.ListAliasRequestsRow) AliasRequest {
	out := AliasRequest{ID: r.ID, Kind: r.Kind, SystemID: r.SystemID, SystemLabel: r.SystemLabel, SystemName: r.SystemName,
		Unit: r.Unit, Alias: r.Alias, AliasWas: r.AliasWas, Note: r.Note, Status: r.Status, Feedback: r.Feedback,
		Current: r.CurrentAlias, Requester: Person{Issuer: r.RequesterIssuer, Subject: r.RequesterSubject},
		RequesterName: r.RequesterName, RequesterEmail: r.RequesterEmail, ReviewerName: r.ReviewerName, ReviewerEmail: r.ReviewerEmail,
		CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time}
	if r.ClosedAt.Valid {
		t := r.ClosedAt.Time
		out.ClosedAt = &t
	}
	if r.Status == RequestWaiting {
		switch r.Kind {
		case RequestAdd:
			if r.CurrentAlias != nil && *r.CurrentAlias != "" {
				out.NowAliasedAs = *r.CurrentAlias
			}
		default:
			out.ChangedSince = r.LatestChange > r.BaseChange
		}
	}
	return out
}

func (s *Store) listRequests(ctx context.Context, p db.ListAliasRequestsParams) ([]AliasRequest, error) {
	rows, err := s.ListAliasRequests(ctx, p)
	if err != nil {
		return nil, fmt.Errorf("list alias requests: %s", SafeError(err))
	}
	out := make([]AliasRequest, 0, len(rows))
	for _, r := range rows {
		out = append(out, requestOf(r))
	}
	return out, nil
}

// MyAliasRequests are by's requests, newest first (R134).
func (s *Store) MyAliasRequests(ctx context.Context, by Person) ([]AliasRequest, error) {
	return s.listRequests(ctx, db.ListAliasRequestsParams{Issuer: &by.Issuer, Subject: &by.Subject, RowLimit: mineShown})
}

// AliasRequestsToReview are the waiting requests, oldest first, or the
// last closed ones, newest first (R135).
func (s *Store) AliasRequestsToReview(ctx context.Context, waiting bool) ([]AliasRequest, error) {
	limit := int32(closedShown)
	if waiting {
		limit = 10_000
	}
	return s.listRequests(ctx, db.ListAliasRequestsParams{Waiting: &waiting, OldestFirst: waiting, RowLimit: limit})
}

// UnitAliasRequests are a radio's waiting requests, for its page in the
// admin's view.
func (s *Store) UnitAliasRequests(ctx context.Context, sys, unit int64) ([]AliasRequest, error) {
	w := true
	return s.listRequests(ctx, db.ListAliasRequestsParams{Waiting: &w, SystemID: &sys, Unit: &unit, OldestFirst: true, RowLimit: 100})
}

// WaitingAliasRequests is how many requests wait for review: the admin
// menu's count.
func (s *Store) WaitingAliasRequests(ctx context.Context) (int64, error) {
	n, err := s.CountWaitingAliasRequests(ctx)
	if err != nil {
		return 0, fmt.Errorf("count alias requests: %s", SafeError(err))
	}
	return n, nil
}

// UnitAliasHistory is a radio's alias history, newest first (R135), which
// admins alone see.
func (s *Store) UnitAliasHistory(ctx context.Context, sys, unit int64) ([]AliasChange, error) {
	rows, err := s.ListAliasChanges(ctx, db.ListAliasChangesParams{SystemID: sys, Unit: unit})
	if err != nil {
		return nil, fmt.Errorf("alias history: %s", SafeError(err))
	}
	out := make([]AliasChange, 0, len(rows))
	for _, r := range rows {
		out = append(out, AliasChange{ID: r.ID, Action: r.Action, AliasBefore: r.AliasBefore, AliasAfter: r.AliasAfter, Via: r.Via,
			AdminName: r.AdminName, AdminEmail: r.AdminEmail, RequestID: r.RequestID, Requested: r.RequesterSubject != nil,
			RequesterName: r.RequesterName, RequesterEmail: r.RequesterEmail, At: r.At.Time})
	}
	return out, nil
}

// review locks a waiting request for an admin's review.
func review(ctx context.Context, q *db.Queries, id int64) (db.LockAliasRequestRow, error) {
	r, err := q.LockAliasRequest(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, refuse(RefusedNotFound, "request_not_found", "There's no such request.")
	}
	if err != nil {
		return r, err
	}
	if r.Status != RequestWaiting {
		return r, refuse(RefusedConflict, "request_closed", "That request isn't waiting any more: it was %s.", strings.ReplaceAll(r.Status, "_", " "))
	}
	return r, nil
}

// ApproveAliasRequest applies a waiting request exactly as it was made,
// as the admin by (R135), in one audited transaction: the request is
// approved, the radio's unit added, changed or deleted, and the change is
// in the audit log (R54) and the radio's history, naming who asked. An add
// for a radio that has an alias of its own now is refused, and the request
// stays waiting, for the admin to reject with feedback.
func (s *Store) ApproveAliasRequest(ctx context.Context, by Actor, id int64) error {
	err := s.Audited(ctx, by, func(q *db.Queries, au *Audit) error {
		r, err := review(ctx, q, id)
		if err != nil {
			return err
		}
		thing := radioKey(r.SystemID, r.Unit)
		if err := au.Lock(AuditUnit, thing); err != nil {
			return err
		}
		own, err := ownUnit(ctx, q, r.SystemID, r.Unit)
		if err != nil {
			return err
		}
		if r.Kind == RequestAdd && own != nil && own.Alias != "" {
			return refuse(RefusedConflict, "unit_has_alias", "%d now has the alias “%s”, so this request can't be approved. Reject it with feedback.", r.Unit, own.Alias)
		}
		if r.Kind != RequestAdd && own == nil {
			return refuse(RefusedConflict, "unit_not_found", "%d has no unit now, so this request can't be approved.", r.Unit)
		}
		// Approved first, so deleting the unit closes only its other
		// waiting requests.
		if err := q.CloseAliasRequest(ctx, db.CloseAliasRequestParams{ID: id, Status: RequestApproved,
			ReviewerIssuer: &by.Issuer, ReviewerSubject: &by.Subject, ReviewerName: &by.Name, ReviewerEmail: &by.Email}); err != nil {
			return err
		}
		label := radioLabel(ctx, q, r.SystemID, r.Unit)
		if err := au.Record(reviewed(r, label, RequestApproved, nil)); err != nil {
			return err
		}
		var before any
		if own != nil {
			before = UnitRecord{SystemID: r.SystemID, From: r.Unit, To: r.Unit, Alias: own.Alias}
		}
		au.req = &requestRef{id: id, issuer: r.RequesterIssuer, subject: r.RequesterSubject}
		if r.Kind == RequestDelete {
			if _, err := q.DeleteUnit(ctx, db.DeleteUnitParams{SystemID: r.SystemID, FirstID: r.Unit, LastID: r.Unit}); err != nil {
				return err
			}
			return au.Record(Change{Kind: AuditUnit, Thing: thing, Label: label, Before: before})
		}
		if _, err := q.PutUnit(ctx, db.PutUnitParams{SystemID: r.SystemID, FirstID: r.Unit, LastID: r.Unit, Alias: *r.Alias}); err != nil {
			return err
		}
		return au.Record(Change{Kind: AuditUnit, Thing: thing, Label: label, Before: before,
			After: UnitRecord{SystemID: r.SystemID, From: r.Unit, To: r.Unit, Alias: *r.Alias}})
	})
	if errors.Is(err, ErrNoActor) {
		return err
	}
	return requestErr("approve the request", err)
}

// RejectAliasRequest rejects a waiting request with feedback for the
// person who asked (R135): 1 to 500 characters. Nothing else changes, and
// no history is written.
func (s *Store) RejectAliasRequest(ctx context.Context, by Actor, id int64, feedback string) error {
	f, err := requestText("feedback", feedback)
	if err != nil {
		return err
	}
	if f == "" {
		return refuse(RefusedInvalid, "feedback_required", "Say why it's rejected: the person who asked sees this.")
	}
	err = s.Audited(ctx, by, func(q *db.Queries, au *Audit) error {
		r, err := review(ctx, q, id)
		if err != nil {
			return err
		}
		if err := q.CloseAliasRequest(ctx, db.CloseAliasRequestParams{ID: id, Status: RequestRejected, Feedback: &f,
			ReviewerIssuer: &by.Issuer, ReviewerSubject: &by.Subject, ReviewerName: &by.Name, ReviewerEmail: &by.Email}); err != nil {
			return err
		}
		return au.Record(reviewed(r, radioLabel(ctx, q, r.SystemID, r.Unit), RequestRejected, &f))
	})
	if errors.Is(err, ErrNoActor) {
		return err
	}
	return requestErr("reject the request", err)
}

// radioLabel names a radio for the audit log, as the admin API's units
// are named: its system's label and its ID, "EX 5001".
func radioLabel(ctx context.Context, q *db.Queries, sys, unit int64) string {
	label := strconv.FormatInt(sys, 10)
	if s, err := q.GetSystem(ctx, sys); err == nil {
		label = s.Label
	}
	return label + " " + strconv.FormatInt(unit, 10)
}

// reviewRecord is a request as the audit log records its review (R54): what
// was asked, and its status and feedback before and after. Every admin
// change is audited, a rejection too, though it changes no unit.
type reviewRecord struct {
	Kind     string  `json:"kind"`
	Alias    *string `json:"alias,omitempty"`
	Status   string  `json:"status"`
	Feedback *string `json:"feedback,omitempty"`
}

// reviewed is a request's review as an audit entry: its status from
// waiting to status, with the feedback of a rejection.
func reviewed(r db.LockAliasRequestRow, label, status string, feedback *string) Change {
	return Change{Kind: AuditAliasRequest, Thing: strconv.FormatInt(r.ID, 10), Label: label,
		Before: reviewRecord{Kind: r.Kind, Alias: r.Alias, Status: RequestWaiting},
		After:  reviewRecord{Kind: r.Kind, Alias: r.Alias, Status: status, Feedback: feedback}}
}

// requestErr passes a refusal on as it is, and keeps anything else's
// detail (which may quote what was sent) out of the error.
func requestErr(what string, err error) error {
	var r *Refusal
	switch {
	case err == nil:
		return nil
	case errors.As(err, &r):
		return r
	}
	return fmt.Errorf("%s: %s", what, SafeError(err))
}

func pgErrCode(err error) (code, constraint string) {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code, pgErr.ConstraintName
	}
	return "", ""
}
