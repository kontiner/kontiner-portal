package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The mail password and the webhook's key go in and never come out.
func TestAlertSettings(t *testing.T) {
	t.Parallel()
	got := 0
	hook := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { got++ }))
	defer hook.Close()
	p := newPortal(t, simulated)
	admin := p.signIn("admin")
	const limits = `"certificateDays":30` +
		`,"readyMinutes":6` +
		`,"memoryPercent":80` +
		`,`
	const mail = limits + `"mail":{"host":"127.0.0.1","port":1,"security":"starttls","user":"u","from":"a@example.com","to":["b@example.com"]}`
	out := p.want(admin, "PUT", "/api/alerts/settings", `{"silentMinutes":7,"diskPercent":90,`+mail+`,"password":"dummy-pw","webhook":"`+hook.URL+`/dummy-key"}`, 200)
	out += p.want(admin, "GET", "/api/alerts", "", 200)
	var test AlertTest
	raw := p.want(admin, "POST", "/api/alerts/test", "{}", 200)
	if err := json.Unmarshal([]byte(raw), &test); err != nil || test.Channels["webhook"] != "" || test.Channels["email"] == "" || got != 1 {
		t.Errorf("test: %s, %d received", raw, got)
	}
	out += raw + p.want(admin, "PUT", "/api/alerts/settings", `{"silentMinutes":0,"diskPercent":90,`+mail+`,"password":null,"webhook":null}`, 400)
	activity := p.want(admin, "GET", "/api/activity", "", 200)
	if !strings.Contains(activity, "node silent for 7 min, disk over 90%, certificate within 30 days, "+
		"too few ready for 6 min, "+
		"memory over 80%, "+
		"email 127.0.0.1, webhook 127.0.0.1:") {
		t.Errorf("activity: %s", activity)
	}
	if all := out + activity; strings.Contains(all, "dummy-pw") || strings.Contains(all, "dummy-key") {
		t.Errorf("shown: %s", all)
	}
	if !strings.Contains(out, `"hasPassword":true`) || !strings.Contains(out, `"silentMinutes":7`) {
		t.Errorf("settings: %s", out)
	}
}
