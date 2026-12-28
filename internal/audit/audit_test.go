package audit

import (
	"slices"
	"testing"
	"time"

	"github.com/savana-id/kontiner-portal/internal/db"
)

func TestEntriesStayOneYear(t *testing.T) {
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	l, now := Log{d}, time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	for _, e := range []Entry{{At: now.AddDate(0, 0, -366), Action: "old"}, {At: now.AddDate(0, 0, -364), Action: "kept"}, {At: now, Action: "new"}} {
		l.Add(t.Context(), e)
	}
	got, err := l.List(t.Context(), 10, 0, "")
	if err != nil || len(got) != 2 || got[0].Action != "new" || got[1].Action != "kept" || !got[0].At.Equal(now) {
		t.Errorf("%+v %v", got, err)
	}
}

func TestResultOfAnOperationOnce(t *testing.T) {
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	l, now := Log{d}, time.Now()
	for _, id := range []string{"b", "a", "b"} { // b is known already the second time
		l.Start(t.Context(), Entry{At: now, User: "ann", Action: "scale", Target: "shop/web"}, id, "replicas 1 -> 2")
	}
	if ids, err := l.Unfinished(t.Context()); err != nil || !slices.Equal(ids, []string{"b", "a"}) {
		t.Errorf("unfinished %q %v", ids, err)
	}
	for _, id := range []string{"b", "b", "ghost"} {
		if err := l.Finish(t.Context(), id, now, "succeeded"); err != nil {
			t.Error(err)
		}
	}
	if ids, err := l.Unfinished(t.Context()); err != nil || !slices.Equal(ids, []string{"a"}) {
		t.Errorf("unfinished %q %v", ids, err)
	}
	got, err := l.List(t.Context(), 10, 0, "")
	if err != nil || len(got) != 4 || got[0].Result != "succeeded: replicas 1 -> 2" || got[0].User != "ann" || got[0].Target != "shop/web" {
		t.Errorf("%+v %v", got, err)
	}
}
