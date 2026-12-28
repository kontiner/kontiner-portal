package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func (p *portal) want(c *http.Client, method, path, body string, status int) string {
	p.t.Helper()
	res, got := p.do(c, method, path, body)
	if res.StatusCode != status {
		p.t.Errorf("%s %s %s: %d %s, want %d", method, path, body, res.StatusCode, got, status)
	}
	return got
}

func (p *portal) boxesOf(c *http.Client) string {
	p.t.Helper()
	var list BoxList
	_ = json.Unmarshal([]byte(p.want(c, "GET", "/api/boxes", "", 200)), &list)
	var names []string
	for _, b := range list.Items {
		names = append(names, b.Name)
	}
	return strings.Join(names, " ")
}

// A user's whole life, from the admin's side and from theirs.
func TestManageUsers(t *testing.T) {
	t.Parallel()
	p := newPortal(t, simulated)
	admin, nadia := p.signIn("admin"), p.browser()
	var made PasswordResponse
	_ = json.Unmarshal([]byte(p.want(admin, "POST", "/api/users", `{"name":"nadia","role":"viewer","boxes":["shop"]}`, 201)), &made)
	p.want(admin, "POST", "/api/users", `{"name":"nadia","role":"viewer","boxes":null}`, 409)

	p.want(nadia, "POST", "/api/session", `{"name":"nadia","password":"`+made.Password+`"}`, 200)
	p.want(nadia, "GET", "/api/boxes", "", 403) // the first password must change
	p.want(nadia, "POST", "/api/password", `{"current":"`+made.Password+`","new":"`+password+`"}`, 200)
	if got := p.boxesOf(nadia); got != "shop" {
		t.Errorf("limited to shop, sees %q", got)
	}

	// Other Boxes count for the next request of the same session.
	p.want(admin, "PUT", "/api/users/nadia", `{"role":"viewer","boxes":["billing","shop"],"disabled":false}`, 204)
	if got := p.boxesOf(nadia); got != "billing shop" {
		t.Errorf("after the change, sees %q", got)
	}
	// Another role ends it.
	p.want(admin, "PUT", "/api/users/nadia", `{"role":"admin","boxes":null,"disabled":false}`, 204)
	p.want(nadia, "GET", "/api/boxes", "", 401)
	nadia = p.signIn("nadia")
	p.want(nadia, "GET", "/api/users", "", 200)
	p.want(admin, "PUT", "/api/users/nadia", `{"role":"viewer","boxes":[],"disabled":false}`, 204)
	nadia = p.signIn("nadia")
	p.want(nadia, "GET", "/api/users", "", 403)
	if got := p.boxesOf(nadia); got != "" {
		t.Errorf("limited to no Box, sees %q", got)
	}

	// Disabling ends the session, its refresh, and signing in.
	p.want(admin, "PUT", "/api/users/nadia", `{"role":"viewer","boxes":[],"disabled":true}`, 204)
	p.want(nadia, "GET", "/api/boxes", "", 401)
	p.want(nadia, "POST", "/api/session/refresh", "", 401)
	p.want(p.browser(), "POST", "/api/session", `{"name":"nadia","password":"`+password+`"}`, 401)
	p.want(admin, "PUT", "/api/users/nadia", `{"role":"viewer","boxes":[],"disabled":false}`, 204)
	nadia = p.signIn("nadia")

	// So does a new password.
	var reset PasswordResponse
	_ = json.Unmarshal([]byte(p.want(admin, "POST", "/api/users/nadia/password", "", 200)), &reset)
	p.want(nadia, "GET", "/api/session", "", 401)
	p.want(nadia, "POST", "/api/session", `{"name":"nadia","password":"`+password+`"}`, 401)
	p.want(nadia, "POST", "/api/session", `{"name":"nadia","password":"`+reset.Password+`"}`, 200)
	p.want(admin, "DELETE", "/api/users/nadia", "", 204)
	p.want(nadia, "GET", "/api/session", "", 401)
	p.want(admin, "DELETE", "/api/users/nadia", "", 404)

	list := p.want(admin, "GET", "/api/users", "", 200)
	if strings.Contains(list, "nadia") || !strings.Contains(list, `{"name":"shop-viewer","role":"viewer","boxes":["shop"],"mustChangePassword":false,"disabled":false}`) {
		t.Errorf("list %s", list)
	}
	if strings.Contains(list, "argon2") {
		t.Error("the list has password hashes")
	}

	entries, err := p.cfg.Log.List(t.Context(), 100, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	var log []string
	for _, e := range slices.Backward(entries) {
		if e.Target != "" {
			log = append(log, e.User+" "+e.Action+" "+e.Target+" "+e.Result)
		}
		for _, secret := range []string{made.Password, reset.Password, password} {
			if strings.Contains(e.Result+e.Target+e.User, secret) {
				t.Errorf("the activity log has a password: %+v", e)
			}
		}
	}
	want := []string{
		"admin add user nadia done: viewer, Boxes shop",
		"admin change user nadia done: viewer, Boxes shop -> viewer, Boxes billing, shop",
		"admin change user nadia done: viewer, Boxes billing, shop -> admin, every Box",
		"admin change user nadia done: admin, every Box -> viewer, no Box",
		"admin change user nadia done: viewer, no Box -> viewer, no Box, disabled",
		"admin change user nadia done: viewer, no Box, disabled -> viewer, no Box",
		"admin reset password nadia done",
		"admin delete user nadia done",
	}
	if !slices.Equal(log, want) {
		t.Errorf("log\n%s\nwant\n%s", strings.Join(log, "\n"), strings.Join(want, "\n"))
	}
}

// Nobody but an admin changes a user, not even their own account.
func TestOnlyAdminsManageUsers(t *testing.T) {
	t.Parallel()
	p := newPortal(t, simulated)
	admin := p.signIn("admin")
	before := p.want(admin, "GET", "/api/users", "", 200)
	for _, who := range []string{"nobody", "viewer", "operator", "shop-operator", "new-admin"} {
		c, status := p.browser(), 401
		if who != "nobody" {
			c, status = p.signIn(who), 403
		}
		for _, target := range []string{"viewer", "operator", "admin"} {
			p.want(c, "PUT", "/api/users/"+target, `{"role":"admin","boxes":null,"disabled":false}`, status)
			p.want(c, "DELETE", "/api/users/"+target, "", status)
			p.want(c, "POST", "/api/users/"+target+"/password", "", status)
		}
		p.want(c, "POST", "/api/users", `{"name":"mallory","role":"admin","boxes":null}`, status)
		if got := p.want(c, "GET", "/api/users", "", status); strings.Contains(got, "shop-viewer") {
			t.Errorf("%s sees the users: %s", who, got)
		}
	}
	if after := p.want(admin, "GET", "/api/users", "", 200); after != before {
		t.Errorf("a refused request changed the users:\n%s\n%s", before, after)
	}
}

func TestUserRequestsThatAreRefused(t *testing.T) {
	t.Parallel()
	p := newPortal(t, simulated)
	admin := p.signIn("admin")
	before := p.want(admin, "GET", "/api/users", "", 200)
	// A missing list must not come to mean every Box.
	p.want(admin, "POST", "/api/users", `{"name":"a","role":"viewer"}`, 400)
	p.want(admin, "POST", "/api/users", `{"name":"a","role":"viewer","boxes":"shop"}`, 400)
	p.want(admin, "POST", "/api/users", `{"name":"a","role":"viewer","boxes":[null]}`, 400)
	p.want(admin, "POST", "/api/users", `{"name":"a","role":"admin","boxes":["shop"]}`, 400)
	p.want(admin, "POST", "/api/users", `{"name":"a","boxes":null}`, 400)
	p.want(admin, "PUT", "/api/users/shop-viewer", `{"role":"viewer","disabled":false}`, 400)
	p.want(admin, "PUT", "/api/users/shop-viewer", `{"role":"viewer","boxes":null}`, 400)
	p.want(admin, "PUT", "/api/users/ghost", `{"role":"viewer","boxes":null,"disabled":false}`, 404)
	p.want(admin, "POST", "/api/users/ghost/password", "", 404)
	// new-admin is an active admin too, so remove that one first.
	p.want(admin, "DELETE", "/api/users/new-admin", "", 204)
	before = strings.Replace(before, `{"name":"new-admin","role":"admin","boxes":null,"mustChangePassword":true,"disabled":false},`, "", 1)
	for method, body := range map[string]string{"DELETE": "", "PUT": `{"role":"operator","boxes":null,"disabled":false}`} {
		if got := p.want(admin, method, "/api/users/admin", body, 409); !strings.Contains(got, "last_admin") {
			t.Errorf("%s the last admin: %s", method, got)
		}
	}
	if after := p.want(admin, "GET", "/api/users", "", 200); after != before {
		t.Errorf("a refused request changed the users:\n%s\n%s", before, after)
	}
	entries, _ := p.cfg.Log.List(t.Context(), 1, 0, "")
	if len(entries) != 1 || entries[0].Result != "refused: last active admin" {
		t.Errorf("log %+v", entries)
	}
}
