package gate

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/RIKIKU/RadioArchive/internal/artwork"
	"github.com/RIKIKU/RadioArchive/internal/store"
	"github.com/RIKIKU/RadioArchive/internal/store/db"
)

// Call artwork (SPEC.md R118-R123; ADR 0061): each public talkgroup's
// picture, chosen when the catalogue is built, by artwork.Choose, from
// what the public_talkgroups view gives. A picture is served by its key
// only while a talkgroup in the catalogue has it, so a hidden or ignored
// talkgroup's own picture is never served (P1, R32): asked for, it's the
// same 404 as a key that never was.

// ErrArtworkUnavailable is the only answer for a picture no public
// talkgroup has, whatever the reason.
var ErrArtworkUnavailable = errors.New("this picture isn't available")

// themed is a picture in one theme.
type themed struct {
	p artwork.Picture
	t artwork.Theme
}

// Artwork is a picture's content type and bytes, by its key, as the
// catalogue at this moment has it.
func (g *Gate) Artwork(ctx context.Context, key string) (string, []byte, error) {
	c, err := g.Catalogue(ctx)
	if err != nil {
		return "", nil, err
	}
	x, ok := c.pictures[key]
	if !ok {
		x, ok = c.patchByKey(key) // a patched call's (ADR 0063)
	}
	if !ok {
		return "", nil, ErrArtworkUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	ct, b, err := g.art.Bytes(ctx, x.p, x.t)
	if errors.Is(err, artwork.ErrNoRegion) || errors.Is(err, pgx.ErrNoRows) {
		// Changed since the catalogue was read: the next has its new key.
		return "", nil, ErrArtworkUnavailable
	}
	return ct, b, err
}

// gateArt is the gate as the renderer's source: only ever asked for a
// picture the catalogue has.
type gateArt struct{ g *Gate }

func (s gateArt) Image(ctx context.Context, id string) (string, []byte, error) {
	row, err := s.g.q.GateArtwork(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil, err
		}
		return "", nil, fmt.Errorf("artwork: %s", store.SafeError(err))
	}
	return row.ContentType, row.Data, nil
}

// Regions reads the regions and their version in one snapshot, so the
// outlines drawn are the version's.
func (s gateArt) Regions(ctx context.Context) (string, []artwork.Region, error) {
	tx, err := s.g.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return "", nil, fmt.Errorf("regions: %s", store.SafeError(err))
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(tx)
	m, err := q.GateRegionMap(ctx)
	if err != nil {
		return "", nil, fmt.Errorf("region map: %s", store.SafeError(err))
	}
	rows, err := q.GateRegions(ctx)
	if err != nil {
		return "", nil, fmt.Errorf("regions: %s", store.SafeError(err))
	}
	out := make([]artwork.Region, 0, len(rows))
	for _, r := range rows {
		reg, err := artwork.RegionOf(r.Name, r.Geometry)
		if err != nil {
			return "", nil, err
		}
		out = append(out, reg)
	}
	return m.Version, out, nil
}
