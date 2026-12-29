package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/savana-id/kontiner/sdk"
)

// manifestCluster knows manifests such as "box: shop".
type manifestCluster struct {
	*changingCluster
	dryErr, previewErr error
	changes            []sdk.RevisionChange
	previews           []string
}

func newManifests() *manifestCluster {
	return &manifestCluster{changingCluster: newChanging(), changes: []sdk.RevisionChange{{Kind: "Workload", Name: "web", Change: "changed",
		Fields: []sdk.FieldChange{{Name: "env", From: hidden, To: hidden}, {Name: "image", From: "web:1", To: "web:2"}}}}}
}

func boxOf(m []byte) string {
	name, _, _ := strings.Cut(strings.TrimPrefix(string(m), "box: "), "\n")
	return name
}

func (c *manifestCluster) at(box string) int64 {
	if box == "new" {
		return 0
	}
	return c.revision
}

func (c *manifestCluster) Apply(_ context.Context, m []byte, o sdk.ApplyOptions) (*sdk.Result, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if o.DryRun {
		return &sdk.Result{Box: boxOf(m)}, c.dryErr
	}
	c.calls = append(c.calls, fmt.Sprintf("%q if %d new %v", m, o.IfRevision, o.IfNew))
	if c.race != nil {
		c.race()
	}
	if c.scaleErr != nil {
		return nil, c.scaleErr
	}
	if o.IfRevision != c.at(boxOf(m)) || o.IfNew != (o.IfRevision == 0) {
		return nil, &sdk.APIError{Status: 412, Code: "conflict", Message: "stale revision"}
	}
	c.revision++
	res := &sdk.Result{OperationID: fmt.Sprintf("op-%d", c.revision), Box: boxOf(m), Revision: c.revision, Phase: sdk.PhaseRunning, Changed: true}
	c.operations[res.OperationID] = res
	return res, nil
}

func (c *manifestCluster) PreviewApply(_ context.Context, m []byte) (*sdk.ApplyPreview, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.previews = append(c.previews, boxOf(m))
	if c.previewErr != nil {
		return nil, c.previewErr
	}
	return &sdk.ApplyPreview{Box: boxOf(m), Revision: c.at(boxOf(m)), Changed: true, Changes: c.changes}, nil
}

func asJSON(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

func manifestLog(t *testing.T, p *portal) []string {
	t.Helper()
	entries, err := p.cfg.Log.List(t.Context(), 100, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range slices.Backward(entries) {
		if strings.Contains(fmt.Sprint(e), hidden) {
			t.Errorf("the log has the manifest: %+v", e)
		}
		if e.Action == "apply manifest" {
			out = append(out, e.User+" "+e.Target+" "+e.Result)
		}
	}
	return out
}

func TestApplyManifest(t *testing.T) {
	t.Parallel()
	for _, x := range []struct{ who, box, on string }{{"shop-operator", "shop", "on revision 4"}, {"operator", "new", "a new Box"}, {"admin", "portal", "on revision 4"}} {
		cluster := newManifests()
		p := newPortal(t, cluster)
		go Follow(t.Context(), cluster, p.cfg.Log, 5*time.Millisecond)
		c := p.signIn(x.who)
		m := "box: " + x.box + "\npassword: " + hidden + "\n"
		body := p.want(c, "POST", "/api/manifest/preview", asJSON(PreviewRequest{Manifest: m}), 200)
		var got ManifestPreview
		if err := json.Unmarshal([]byte(body), &got); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(body, hidden) || got.Box != x.box || got.Revision != cluster.at(x.box) || !got.Changed ||
			!strings.Contains(body, `"fields":[{"name":"env"},{"name":"image","from":"web:1","to":"web:2"}]`) {
			t.Errorf("preview %s", body)
		}
		if len(cluster.calls) != 0 || len(manifestLog(t, p)) != 0 {
			t.Error("the preview did something")
		}
		if got := p.want(c, "POST", "/api/manifest", asJSON(ApplyRequest{m, got.Box, got.Revision, got.Token}), 202); strings.TrimSpace(got) != `{"operation":"op-5"}` {
			t.Error(got)
		}
		if want := []string{fmt.Sprintf("%q if %d new %v", m, got.Revision, got.Revision == 0)}; !slices.Equal(cluster.calls, want) {
			t.Errorf("the master got %q, want %q", cluster.calls, want)
		}
		cluster.set(func() { cluster.operations["op-5"].Phase = sdk.PhaseFailed })
		want := []string{x.who + " " + x.box + " started: " + x.on, x.who + " " + x.box + " failed: " + x.on}
		for range 200 {
			if slices.Equal(manifestLog(t, p), want) {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if got := manifestLog(t, p); !slices.Equal(got, want) {
			t.Errorf("log %q, want %q", got, want)
		}
	}
}

func TestPreviewManifestRefused(t *testing.T) {
	t.Parallel()
	cluster := newManifests()
	p := newPortal(t, cluster)
	for _, x := range []struct {
		who, box string
		status   int
	}{{"viewer", "shop", 403}, {"shop-viewer", "shop", 403}, {"new-admin", "shop", 403}, {"shop-operator", "billing", 403}, {"shop-operator", "new", 403},
		{"operator", "portal", 403}, {"admin", "plugin-vault", 403}, {"operator", "Not A Box", 403}} {
		if got := p.want(p.signIn(x.who), "POST", "/api/manifest/preview", asJSON(PreviewRequest{Manifest: "box: " + x.box}), x.status); strings.Contains(got, "image") {
			t.Errorf("%+v: %s", x, got)
		}
	}
	p.want(p.browser(), "POST", "/api/manifest/preview", asJSON(PreviewRequest{Manifest: "box: shop"}), 401)
	if len(cluster.previews) != 0 {
		t.Errorf("the master compared %q", cluster.previews)
	}
	c := p.signIn("operator")
	for _, body := range []string{``, `{}`, `{"manifest":" \n"}`, `{"manifest":"box: shop","box":"shop"}`, asJSON(PreviewRequest{Manifest: strings.Repeat("x", maxManifest+1)}), asJSON(PreviewRequest{Manifest: strings.Repeat("x", maxManifestBody)})} {
		p.want(c, "POST", "/api/manifest/preview", body, 400)
	}
	p.want(c, "POST", "/api/manifest/preview", asJSON(PreviewRequest{Manifest: "box: shop\n" + strings.Repeat("\n", maxManifest-10)}), 200) // twice as long in JSON
}

// Only what this user has previewed can be applied.
func TestApplyWithoutPreview(t *testing.T) {
	t.Parallel()
	cluster := newManifests()
	p := newPortal(t, cluster)
	see := func(who, m string) ApplyRequest {
		var got ManifestPreview
		if err := json.Unmarshal([]byte(p.want(p.signIn(who), "POST", "/api/manifest/preview", asJSON(PreviewRequest{Manifest: m}), 200)), &got); err != nil {
			t.Fatal(err)
		}
		return ApplyRequest{m, got.Box, got.Revision, got.Token}
	}
	good := see("operator", "box: shop")
	c := p.signIn("operator")
	for _, change := range []func(*ApplyRequest){
		func(r *ApplyRequest) { r.Token = "" }, func(r *ApplyRequest) { r.Manifest += " " }, func(r *ApplyRequest) { r.Revision = 5 },
		func(r *ApplyRequest) { r.Box = "billing" }, func(r *ApplyRequest) { r.Token = see("admin", "box: shop").Token },
		func(r *ApplyRequest) { r.Manifest = "box: billing" }} {
		r := good
		change(&r)
		if got := code(t, p.want(c, "POST", "/api/manifest", asJSON(r), 409)); got != "preview_needed" {
			t.Error(got)
		}
	}
	p.want(p.signIn("viewer"), "POST", "/api/manifest", asJSON(good), 403)
	if len(cluster.calls) != 0 {
		t.Fatalf("the master got %q", cluster.calls)
	}

	cluster.set(func() { cluster.revision = 5 })
	if got := code(t, p.want(c, "POST", "/api/manifest", asJSON(good), 409)); got != "box_changed" {
		t.Error(got)
	}
	again := see("operator", "box: shop")
	p.want(c, "POST", "/api/manifest", asJSON(again), 202)

	// The user may no longer use the Box.
	mine := see("shop-operator", "box: shop")
	p.want(p.signIn("admin"), "PUT", "/api/users/shop-operator", `{"role":"operator","boxes":["billing"],"disabled":false}`, 204)
	p.want(p.signIn("shop-operator"), "POST", "/api/manifest", asJSON(mine), 404)
}

// Not parallel: it reads the portal's own log.
func TestManifestErrors(t *testing.T) {
	var out lines
	before := log.Writer()
	log.SetOutput(&out)
	defer log.SetOutput(before)
	for _, x := range []struct {
		err          error
		status       int
		code         string
		quotes, said string // what the user reads, and what the log says of an apply
	}{
		{&sdk.APIError{Status: 400, Code: "invalid", Message: "invalid manifest", Problems: []string{"line 3: " + hidden, "replicas"}}, 400, "invalid", "\nline 3: " + hidden + "\nreplicas", "refused: on revision 4: not valid"},
		{&sdk.APIError{Status: 400, Code: "invalid", Message: hidden}, 400, "invalid", hidden, "refused: on revision 4: not valid"},
		{&sdk.APIError{Status: 403, Code: "forbidden", Message: hidden}, 400, "invalid", "API access", "refused: on revision 4: not valid"},
		{&sdk.APIError{Status: 409, Code: "incompatible_version", Message: hidden}, 502, "cluster_too_old", "Upgrade it", "refused: on revision 4: Kontiner is too old"},
		{&sdk.APIError{Status: 500, Code: "internal", Message: hidden}, 502, "cluster_error", "", "failed: on revision 4: the master answered with an error"},
		{&sdk.TransportError{Err: errors.New("timeout")}, 502, "", "", "unknown: on revision 4: the master did not answer"},
	} {
		check := func(where, body string) {
			t.Helper()
			var b ErrorBody
			if err := json.Unmarshal([]byte(body), &b); err != nil || x.code != "" && b.Error.Code != x.code || !strings.Contains(b.Error.Message, x.quotes) || x.status == 502 && strings.Contains(body, hidden) {
				t.Errorf("%s, %v: %s", where, x.err, body)
			}
		}
		for i := range 2 {
			cluster := newManifests()
			if i == 0 {
				cluster.dryErr = x.err
			} else {
				cluster.previewErr = x.err
			}
			p := newPortal(t, cluster)
			check("preview", p.want(p.signIn("operator"), "POST", "/api/manifest/preview", asJSON(PreviewRequest{Manifest: "box: shop"}), x.status))
		}
		cluster := newManifests()
		p := newPortal(t, cluster)
		c := p.signIn("operator")
		var got ManifestPreview
		json.Unmarshal([]byte(p.want(c, "POST", "/api/manifest/preview", asJSON(PreviewRequest{Manifest: "box: shop"}), 200)), &got)
		cluster.set(func() { cluster.scaleErr = x.err })
		check("apply", p.want(c, "POST", "/api/manifest", asJSON(ApplyRequest{"box: shop", got.Box, got.Revision, got.Token}), x.status))
		entries, err := p.cfg.Log.List(t.Context(), 100, 0, "")
		if err != nil || len(entries) == 0 || entries[0].Result != x.said || strings.Contains(fmt.Sprint(entries), hidden) {
			t.Errorf("%v: log %+v %v", x.err, entries, err)
		}
	}
	log.SetOutput(before)
	if got := bytes.TrimSpace(out.Bytes()); bytes.Contains(got, []byte(hidden)) || len(got) == 0 {
		t.Errorf("the portal's log: %s", got)
	}
}

// loadCluster gives the manifest of a Box, as the master writes it.
type loadCluster struct {
	*manifestCluster
	err  error
	text string
}

func (c *loadCluster) GetManifest(_ context.Context, box string) (*sdk.BoxManifest, error) {
	if c.err != nil {
		return nil, c.err
	}
	return &sdk.BoxManifest{Box: box, Revision: c.at(box), Manifest: c.text}, nil
}

func newLoad() *loadCluster {
	return &loadCluster{manifestCluster: newManifests(), text: "box: shop\nenv: " + hidden + "\n"}
}

func TestLoadManifest(t *testing.T) {
	t.Parallel()
	cluster := newLoad()
	p := newPortal(t, cluster)
	const path = "/api/boxes/shop/manifest"
	for _, x := range []struct {
		who, box string
		status   int
	}{{"viewer", "shop", 403}, {"shop-viewer", "shop", 403}, {"new-admin", "shop", 403}, {"shop-operator", "billing", 404}, {"operator", "ghost", 404},
		{"operator", "portal", 403}, {"admin", "plugin-vault", 403}} {
		if got := p.want(p.signIn(x.who), "POST", "/api/boxes/"+x.box+"/manifest", "", x.status); strings.Contains(got, hidden) {
			t.Errorf("%+v: %s", x, got)
		}
	}
	p.want(p.browser(), "POST", path, "", 401)
	c := p.signIn("shop-operator")
	res, body := p.do(c, "POST", path, "")
	var got LoadedManifest
	if err := json.Unmarshal([]byte(body), &got); err != nil || res.StatusCode != 200 || res.Header.Get("Cache-Control") != "no-store" ||
		got != (LoadedManifest{LoadedFrom{"shop", 4}, cluster.text}) {
		t.Fatalf("%d %s %v", res.StatusCode, body, err)
	}
	activity := p.want(p.signIn("admin"), "GET", "/api/activity", "", 200)
	if !strings.Contains(activity, "shown: revision 4") || !strings.Contains(activity, "refused: the portal's own Box") || strings.Contains(activity, hidden) {
		t.Error(activity)
	}

	// Unchanged, it changes nothing, and an edit of it is applied after a preview.
	preview := func(m string, from LoadedFrom, status int) string {
		return p.want(c, "POST", "/api/manifest/preview", asJSON(PreviewRequest{Manifest: m, Loaded: &from}), status)
	}
	var seen ManifestPreview
	if err := json.Unmarshal([]byte(preview(got.Manifest, got.LoadedFrom, 200)), &seen); err != nil || seen.Revision != 4 {
		t.Fatalf("%+v %v", seen, err)
	}
	p.want(c, "POST", "/api/manifest", asJSON(ApplyRequest{got.Manifest, "shop", 4, ""}), 409)
	p.want(c, "POST", "/api/manifest", asJSON(ApplyRequest{got.Manifest, "shop", 4, seen.Token}), 202)

	// Now the Box is at revision 5: what was loaded before is not previewed.
	if got := preview(got.Manifest, got.LoadedFrom, 409); code(t, got) != "box_changed" || strings.Contains(got, "token") {
		t.Error(got)
	}
	preview(got.Manifest, LoadedFrom{"shop", 5}, 200)
	if got := p.want(p.signIn("operator"), "POST", "/api/manifest/preview", asJSON(PreviewRequest{Manifest: "box: billing", Loaded: &LoadedFrom{"shop", 5}}), 409); code(t, got) != "other_box" {
		t.Error(got)
	}
}

func TestLoadManifestFails(t *testing.T) {
	t.Parallel()
	cluster := newLoad()
	p := newPortal(t, cluster)
	c := p.signIn("operator")
	for _, x := range []struct {
		err    error
		status int
		code   string
	}{{sdk.ErrIncompatible, 502, "cluster_too_old"}, {&sdk.APIError{Status: 409, Code: "conflict", Message: hidden}, 409, "not_loadable"},
		{&sdk.APIError{Status: 404, Code: "not_found"}, 404, "not_found"}, {&sdk.APIError{Status: 500, Code: "internal", Message: hidden}, 502, "cluster_error"}} {
		cluster.err = x.err
		if got := p.want(c, "POST", "/api/boxes/shop/manifest", "", x.status); code(t, got) != x.code || strings.Contains(got, hidden) {
			t.Error(got)
		}
	}
	cluster.err, cluster.text = nil, " "
	p.want(c, "POST", "/api/boxes/shop/manifest", "", 502)
	if got := p.want(p.signIn("admin"), "GET", "/api/activity", "", 200); strings.Contains(got, "show manifest") {
		t.Error("nothing was shown: " + got)
	}
}
