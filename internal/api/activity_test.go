package api

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/savana-id/kontiner-portal/internal/audit"
)

func TestActivityPages(t *testing.T) {
	t.Parallel()
	p := newPortal(t, simulated)
	now := time.Now()
	for i := range activityPage + 9 {
		user, target := "budi", ""
		if i%10 == 0 {
			user, target = "admin", "nadia"
		}
		p.cfg.Log.Add(t.Context(), audit.Entry{At: now, User: user, Action: fmt.Sprint("act ", i), Target: target, Result: "done"})
	}
	admin := p.signIn("admin") // the newest entry, and the 60th
	get := func(query string) (list ActivityList) {
		t.Helper()
		if err := json.Unmarshal([]byte(p.want(admin, "GET", "/api/activity"+query, "", 200)), &list); err != nil {
			t.Fatal(err)
		}
		return list
	}
	first := get("")
	if len(first.Items) != activityPage || !first.More || first.Items[0].Action != "sign in" {
		t.Fatalf("first page: %d entries, more %v, %+v", len(first.Items), first.More, first.Items[0])
	}
	last := first.Items[activityPage-1]
	second := get(fmt.Sprint("?before=", last.ID))
	if len(second.Items) != 10 || second.More || second.Items[0].ID != last.ID-1 || second.Items[9].Action != "act 0" {
		t.Errorf("second page: %d entries, more %v", len(second.Items), second.More)
	}
	// By the one who acted, and by the one it was done to.
	if got := get("?user=nadia"); len(got.Items) != 6 || got.Items[0].User != "admin" {
		t.Errorf("nadia: %+v", got.Items)
	}
	if got := get("?user=ghost"); len(got.Items) != 0 || got.Items == nil {
		t.Errorf("ghost: %+v", got.Items)
	}
	p.want(admin, "GET", "/api/activity?before=x", "", 400)
}
