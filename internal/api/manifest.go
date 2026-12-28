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

	"github.com/savana-id/kontiner/sdk"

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
	p, err := s.Cluster.PreviewApply(r.Context(), []byte(req.Manifest))
	if err != nil {
		manifestError(w, r, err)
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
