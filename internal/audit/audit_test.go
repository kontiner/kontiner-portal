package audit

import (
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
