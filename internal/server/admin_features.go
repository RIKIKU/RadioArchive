package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/RIKIKU/RadioArchive/internal/features"
)

// The Features page (R143-R143f; ADR 0082): each feature being tried out,
// and who can see it, Off, Admins, Chosen testers or Everyone, with its
// testers. The features are declared in the code (internal/features), so
// nobody makes one up here, and a key that isn't declared is a route that
// doesn't exist. Every change is in the audit log.

// FeaturesPage is GET /api/v1/admin/features.
type FeaturesPage struct {
	Features []features.State `json:"features"`
}

// FeatureChange is the body of PUT /api/v1/admin/features/{key}.
type FeatureChange struct {
	Access features.Access `json:"access"`
}

// WithFeatures serves the Features page from g.
func (a *Admin) WithFeatures(g *features.Gate) *Admin {
	a.features = g
	return a
}

func (a *Admin) featuresRoutes(api *API) {
	api.handle(AdminRoute, "GET "+AdminPath+"/features", a.signedIn(a.getFeatures))
	api.handle(AdminRoute, "PUT "+AdminPath+"/features/{key}", a.signedIn(a.putFeature))
	api.handle(AdminRoute, "PUT "+AdminPath+"/features/{key}/testers/{subject}", a.signedIn(a.putFeatureTester))
	api.handle(AdminRoute, "DELETE "+AdminPath+"/features/{key}/testers/{subject}", a.signedIn(a.deleteFeatureTester))
}

func (a *Admin) featuresFailed(w http.ResponseWriter, what string, err error) {
	a.log.Error("features failed", "step", what, "error", err.Error())
	writeJSON(w, http.StatusInternalServerError, adminError{Code: "features_unavailable",
		Message: "The features' settings can't be read or changed just now. Try again in a minute."})
}

func (a *Admin) getFeatures(w http.ResponseWriter, r *http.Request, _ string) {
	list, err := a.features.List(r.Context())
	if err != nil {
		a.featuresFailed(w, "list", err)
		return
	}
	writeJSON(w, http.StatusOK, FeaturesPage{Features: list})
}

// writeFeature answers with one feature as it is now.
func (a *Admin) writeFeature(w http.ResponseWriter, r *http.Request, key string) {
	list, err := a.features.List(r.Context())
	if err != nil {
		a.featuresFailed(w, "list", err)
		return
	}
	for _, f := range list {
		if f.Key == key {
			writeJSON(w, http.StatusOK, f)
			return
		}
	}
	http.NotFound(w, r)
}

// feature is the declared feature a route names; false, answered as a
// route that doesn't exist, for any other.
func (a *Admin) feature(w http.ResponseWriter, r *http.Request) (features.Feature, bool) {
	f, ok := a.features.Find(r.PathValue("key"))
	if !ok {
		http.NotFound(w, r)
	}
	return f, ok
}

func (a *Admin) putFeature(w http.ResponseWriter, r *http.Request, who string) {
	f, ok := a.feature(w, r)
	if !ok {
		return
	}
	var req FeatureChange
	dec := json.NewDecoder(io.LimitReader(r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, adminError{Code: "invalid_body", Message: "The request body isn't valid."})
		return
	}
	by, _ := AdminFrom(r.Context())
	from, err := a.features.Set(r.Context(), by.Actor(), f.Key, req.Access)
	switch {
	case errors.Is(err, features.ErrAccess):
		writeJSON(w, http.StatusUnprocessableEntity, adminError{Code: "invalid_access",
			Message: "Choose who can see it: off, admins, testers (chosen testers) or everyone."})
		return
	case err != nil:
		a.featuresFailed(w, "change", err)
		return
	}
	// Who, from what, to what, by account ID; the log line has when.
	a.log.Info("feature access changed", "feature", f.Key, "admin", who, "from", string(from), "to", string(req.Access))
	a.writeFeature(w, r, f.Key)
}

func (a *Admin) putFeatureTester(w http.ResponseWriter, r *http.Request, who string) {
	f, ok := a.feature(w, r)
	if !ok {
		return
	}
	by, _ := AdminFrom(r.Context())
	added, err := a.features.AddTester(r.Context(), by.Actor(), f.Key, r.PathValue("subject"))
	switch {
	case errors.Is(err, features.ErrNoAccount):
		writeJSON(w, http.StatusUnprocessableEntity, adminError{Code: "account_not_active",
			Message: "Only an account that has signed in and isn't disabled can be chosen."})
		return
	case err != nil:
		a.featuresFailed(w, "add tester", err)
		return
	}
	if added {
		a.log.Info("feature tester added", "feature", f.Key, "admin", who)
	}
	a.writeFeature(w, r, f.Key)
}

func (a *Admin) deleteFeatureTester(w http.ResponseWriter, r *http.Request, who string) {
	f, ok := a.feature(w, r)
	if !ok {
		return
	}
	by, _ := AdminFrom(r.Context())
	removed, err := a.features.RemoveTester(r.Context(), by.Actor(), f.Key, r.PathValue("subject"))
	if err != nil {
		a.featuresFailed(w, "remove tester", err)
		return
	}
	if removed {
		a.log.Info("feature tester removed", "feature", f.Key, "admin", who)
	}
	a.writeFeature(w, r, f.Key)
}
