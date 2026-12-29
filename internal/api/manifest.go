package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/audit"
	"github.com/savana-id/kontiner-portal/internal/auth"
)

const (
	maxManifest = 1 << 20 // as in Kontiner
	// maxManifestBody leaves room for JSON's escapes.
	maxManifestBody = 3 << 20
)

// PreviewRequest is the body of POST /api/manifest/preview.
type PreviewRequest struct {
	Manifest string `json:"manifest"`
	// Loaded, when set, is the Box and the revision that the manifest was made
	// from by loadManifest. For another one, the preview is refused.
	Loaded *LoadedFrom `json:"loaded,omitempty"`
}

// LoadedFrom is what an edited manifest was made from.
type LoadedFrom struct {
	Box      string `json:"box"`
	Revision int64  `json:"revision"`
}

// LoadedManifest is the desired revision of a Box, to edit it.
type LoadedManifest struct {
	LoadedFrom
	Manifest string `json:"manifest"`
}

// loadManifest answers with the manifest of a Box. It has the values of
// variables and files, which an edit needs to keep them and which can be
// passwords, so it is for who may change the Box, and the activity log says
// who saw it. Of Secrets and Configs it has only the names.
func (s *server) loadManifest(w http.ResponseWriter, r *http.Request, u auth.User) {
	b := s.box(w, r, u)
	if b == nil {
		return
	}
	if pluginBox(b.Name) {
		writeError(w, http.StatusForbidden, "plugin_managed", "A plugin manages this Box, so it cannot be changed here.")
		return
	}
	record := func(result string) {
		s.Log.Add(r.Context(), audit.Entry{At: time.Now(), User: u.Name, Action: "show manifest", Target: b.Name, Result: result, Source: address(r)})
	}
	if b.Name == portalBox && !u.Role.AtLeast(auth.Admin) {
		record("refused: the portal's own Box")
		writeError(w, http.StatusForbidden, "forbidden", "Only an admin may change the portal's own Box.")
		return
	}
	m, err := s.Cluster.GetManifest(r.Context(), b.Name)
	switch {
	case errors.Is(err, sdk.ErrNotFound):
		noBox(w)
	case errors.Is(err, sdk.ErrIncompatible):
		writeError(w, http.StatusBadGateway, "cluster_too_old", "This version of Kontiner cannot give the manifest of a Box. Upgrade it first.")
	case errors.Is(err, sdk.ErrConflict):
		writeError(w, http.StatusConflict, "not_loadable", "Kontiner cannot write this Box as a manifest without losing something. Use the file that it was applied from.")
	case err != nil:
		clusterError(w, r, err)
	case m.Box != b.Name || m.Revision < 1 || strings.TrimSpace(m.Manifest) == "":
		log.Printf("portal: the manifest of Box %s is not complete", b.Name)
		writeError(w, http.StatusBadGateway, "cluster_error", "The answer of Kontiner is not complete. Try again.")
	default:
		record(fmt.Sprintf("shown: revision %d", m.Revision))
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, LoadedManifest{LoadedFrom{m.Box, m.Revision}, m.Manifest})
	}
}

// ManifestPreview is what applying a manifest would change now.
type ManifestPreview struct {
	Box      string   `json:"box"`      // as the manifest names it
	Revision int64    `json:"revision"` // 0 for a Box that does not exist yet
	Changed  bool     `json:"changed"`
	Changes  []Change `json:"changes"`
	// Token proves to applyManifest that this user saw this preview.
	Token string `json:"token"`
}

// ApplyRequest is the body of POST /api/manifest: what was previewed.
type ApplyRequest struct {
	Manifest string `json:"manifest"`
	Box      string `json:"box"`
	Revision int64  `json:"revision"`
	Token    string `json:"token"`
}

// previewManifest answers what a manifest would change. It records nothing.
func (s *server) previewManifest(w http.ResponseWriter, r *http.Request, u auth.User) {
	var req PreviewRequest
	if !decode(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Manifest) == "" || len(req.Manifest) > maxManifest {
		writeError(w, http.StatusBadRequest, "invalid", "Give a manifest of at most 1 MiB.")
		return
	}
	// A dry run looks at the manifest alone. Only when it has told the Box may
	// the answer tell something of that Box.
	dry, err := s.Cluster.Apply(r.Context(), []byte(req.Manifest), sdk.ApplyOptions{DryRun: true})
	if err != nil {
		manifestError(w, r, err)
		return
	}
	switch {
	case !auth.ValidBox(dry.Box) || !u.MayUseBox(dry.Box):
		writeError(w, http.StatusForbidden, "forbidden", fmt.Sprintf("This manifest is for Box %s, which you may not use.", dry.Box))
		return
	case pluginBox(dry.Box):
		writeError(w, http.StatusForbidden, "plugin_managed", "A plugin manages this Box, so it cannot be changed here.")
		return
	case dry.Box == portalBox && !u.Role.AtLeast(auth.Admin):
		writeError(w, http.StatusForbidden, "forbidden", "Only an admin may change the portal's own Box.")
		return
	}
	if req.Loaded != nil && req.Loaded.Box != dry.Box {
		writeError(w, http.StatusConflict, "other_box", fmt.Sprintf("This manifest is for Box %s, but it was loaded from Box %s.", dry.Box, req.Loaded.Box))
		return
	}
	p, err := s.Cluster.PreviewApply(r.Context(), []byte(req.Manifest))
	if err != nil {
		manifestError(w, r, err)
		return
	}
	if req.Loaded != nil && req.Loaded.Revision != p.Revision {
		writeError(w, http.StatusConflict, "box_changed", fmt.Sprintf("Box %s changed after it was loaded: from revision %d to %d. Load it again.", dry.Box, req.Loaded.Revision, p.Revision))
		return
	}
	writeJSON(w, http.StatusOK, ManifestPreview{Box: dry.Box, Revision: p.Revision, Changed: p.Changed, Changes: changesOf(p.Changes),
		Token: s.previewToken(u, dry.Box, p.Revision, req.Manifest)})
}

// applyManifest applies a manifest that the user has previewed, if the Box is
// still as it was then.
func (s *server) applyManifest(w http.ResponseWriter, r *http.Request, u auth.User) {
	var req ApplyRequest
	if !decode(w, r, &req) {
		return
	}
	if !hmac.Equal([]byte(req.Token), []byte(s.previewToken(u, req.Box, req.Revision, req.Manifest))) {
		writeError(w, http.StatusConflict, "preview_needed", "This is not what you previewed. Preview it again.")
		return
	}
	if !u.MayUseBox(req.Box) { // no longer
		noBox(w)
		return
	}
	what := fmt.Sprintf("on revision %d", req.Revision)
	if req.Revision == 0 {
		what = "a new Box"
	}
	s.change(w, r, u, &sdk.Box{Name: req.Box, Revision: req.Revision}, req.Revision, "apply manifest", req.Box, what,
		func(ctx context.Context) (*sdk.Result, error) {
			res, err := s.Cluster.Apply(ctx, []byte(req.Manifest), sdk.ApplyOptions{IfRevision: req.Revision, IfNew: req.Revision == 0})
			return res, withoutManifest(err)
		})
}

// previewToken is made of all that a preview was about. Only this process can
// make one, so after a restart the user previews again.
func (s *server) previewToken(u auth.User, box string, revision int64, manifest string) string {
	h := hmac.New(sha256.New, s.previewKey)
	fmt.Fprintf(h, "%q %q %d %x", u.Name, box, revision, sha256.Sum256([]byte(manifest)))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

// refusedManifest tells the user what is wrong with a manifest. It can quote
// the manifest, so it must not get into a log.
type refusedManifest struct{ message string }

func (*refusedManifest) Error() string { return "the manifest was refused" }

// withoutManifest returns err without the master's words, which can quote the
// manifest, but for those that are for the user.
func withoutManifest(err error) error {
	var api *sdk.APIError
	if !errors.As(err, &api) {
		return err
	}
	switch {
	case errors.Is(err, sdk.ErrInvalid):
		problems := api.Problems
		if len(problems) == 0 {
			problems = []string{api.Message}
		}
		return &refusedManifest{"The manifest is not valid:\n" + strings.Join(problems, "\n")}
	case errors.Is(err, sdk.ErrForbidden):
		return &refusedManifest{"Kontiner does not allow this manifest. Only a plugin's Box can have API access."}
	}
	return &sdk.APIError{Status: api.Status, Code: api.Code, Message: "(left out, as it can quote the manifest)"}
}

func manifestError(w http.ResponseWriter, r *http.Request, err error) {
	err = withoutManifest(err)
	var refused *refusedManifest
	switch {
	case errors.As(err, &refused):
		writeError(w, http.StatusBadRequest, "invalid", refused.message)
	case errors.Is(err, sdk.ErrIncompatible):
		log.Printf("portal: %s %s: %v", r.Method, r.URL.Path, err)
		writeError(w, http.StatusBadGateway, "cluster_too_old", "This version of Kontiner cannot preview a manifest. Upgrade it first.")
	default:
		clusterError(w, r, err)
	}
}
