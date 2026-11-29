package public

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/RIKIKU/RadioArchive/internal/gate"
)

// A call's picture (SPEC.md R118-R121; ADR 0061), by the key the
// catalogue gives a talkgroup. The gate serves a key only while a public
// talkgroup has it: a hidden or ignored talkgroup's own picture, an old
// key, and a key that never was all answer the same 404 (P1, R32).

// ArtworkPath is a picture, by its key.
const ArtworkPath = "/api/v1/artwork/{key}"

// ArtworkURL is the path of a picture's key.
func ArtworkURL(key string) string { return "/api/v1/artwork/" + key }

// artworkUnavailable is the one answer for a key no public talkgroup's
// picture has, whatever the reason.
var artworkUnavailable = apiError{Code: "artwork_unavailable", Message: "This picture isn't available."}

func (a *API) artwork(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	ct, b, err := "", []byte(nil), error(nil)
	if validKey(key) {
		ct, b, err = a.g.Artwork(r.Context(), key)
	} else {
		err = gate.ErrArtworkUnavailable
	}
	if errors.Is(err, gate.ErrArtworkUnavailable) {
		writeJSON(w, http.StatusNotFound, artworkUnavailable)
		return
	}
	if err != nil {
		a.failed(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", ct)
	// The key is a fingerprint of the picture (R120): it never changes
	// under it. Private, as recordings are (R74): a shared cache doesn't
	// keep it after its talkgroup is hidden.
	h.Set("Cache-Control", gate.CacheControl)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(b)
	}
}

// validKey is a key's shape: 32 lower-case hex digits.
func validKey(k string) bool {
	if len(k) != 32 {
		return false
	}
	for _, c := range k {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
