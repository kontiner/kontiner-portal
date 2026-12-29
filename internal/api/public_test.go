package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNewPublic(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		host  string
		allow []string
		ok    bool
	}{
		{"portal.example.com", []string{"10.0.0.0/8"}, true},
		{"Portal.example.com", []string{"10.1.2.3/8", "192.0.2.7", "2001:db8::/32", "::1"}, true},
		{"", []string{"10.0.0.0/8"}, false},
		{"localhost", []string{"10.0.0.0/8"}, false},
		{"127.0.0.1", []string{"10.0.0.0/8"}, false},
		{"portal.example.com:443", []string{"10.0.0.0/8"}, false},
		{"https://portal.example.com", []string{"10.0.0.0/8"}, false},
		{"portal.example.com", nil, false},
		{"portal.example.com", []string{""}, false},
		{"portal.example.com", []string{"10.0.0.0/33"}, false},
		{"portal.example.com", []string{"10.0.0"}, false},
		{"portal.example.com", []string{"::ffff:10.0.0.0/104"}, false},
		{"portal.example.com", []string{"10.0.0.0/8", "intranet"}, false},
	} {
		if p, err := NewPublic(c.host, c.allow); (err == nil) != c.ok || (p != nil) != c.ok {
			t.Errorf("%q %q: %v", c.host, c.allow, err)
		}
	}
}

func TestPublicAccess(t *testing.T) {
	t.Parallel()
	p, err := NewPublic("portal.example.com", []string{"10.0.0.0/8", "2001:db8::/32", "192.0.2.7"})
	if err != nil {
		t.Fatal(err)
	}
	const host = "portal.example.com"
	for _, c := range []struct {
		name, host, proto string
		forwarded         []string
		from              string // "" is refused
	}{
		{"inside", host, "https", []string{"10.1.2.3"}, "10.1.2.3"},
		{"upper case and a port", "PORTAL.example.com:8443", "https", []string{"10.1.2.3"}, "10.1.2.3"},
		{"IPv6", host, "https", []string{"2001:db8::5"}, "2001:db8::5"},
		{"one address", host, "https", []string{"192.0.2.7"}, "192.0.2.7"},
		{"IPv4 in IPv6", host, "https", []string{"::ffff:10.1.2.3"}, "10.1.2.3"},
		{"next to the address", host, "https", []string{"192.0.2.8"}, ""},
		{"outside", host, "https", []string{"203.0.113.9"}, ""},
		{"outside, but says it is inside", host, "https", []string{"10.1.2.3, 203.0.113.9"}, ""},
		{"the same in two headers", host, "https", []string{"10.1.2.3", "203.0.113.9"}, ""},
		{"inside, but says it is elsewhere", host, "https", []string{"203.0.113.9, 10.1.2.3"}, "10.1.2.3"},
		{"past the controller", host, "https", nil, ""},
		{"no address", host, "https", []string{""}, ""},
		{"not an address", host, "https", []string{"unknown"}, ""},
		{"no HTTPS", host, "http", []string{"10.1.2.3"}, ""},
		{"another name", "evil.example", "https", []string{"10.1.2.3"}, ""},
		{"a longer name", host + ".evil.example", "https", []string{"10.1.2.3"}, ""},
		{"port-forward", "127.0.0.1:8080", "", nil, "198.51.100.1"},
		{"a local name through the controller", "127.0.0.1:8080", "https", []string{"10.1.2.3"}, ""},
	} {
		got := ""
		h := protect(p, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = address(r) }))
		r := httptest.NewRequest("GET", "/api/session", nil)
		r.Host, r.RemoteAddr = c.host, "198.51.100.1:4000"
		if c.proto != "" {
			r.Header.Set("X-Forwarded-Proto", c.proto)
		}
		for _, f := range c.forwarded {
			r.Header.Add("X-Forwarded-For", f)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if want := map[bool]int{true: 200, false: 403}[c.from != ""]; got != c.from || w.Code != want {
			t.Errorf("%s: %d, from %q", c.name, w.Code, got)
		}
		if w.Header().Get("X-Content-Type-Options") != "nosniff" || strings.Contains(w.Body.String(), "10.0.0.0") {
			t.Errorf("%s: %v %s", c.name, w.Header(), w.Body)
		}
	}
}

// Without an Ingress the name and the address of a proxy mean nothing.
func TestNoPublicAccess(t *testing.T) {
	t.Parallel()
	for host, want := range map[string]int{"portal.example.com": 403, "127.0.0.1:8080": 200} {
		got := ""
		r := httptest.NewRequest("GET", "/", nil)
		r.Host, r.RemoteAddr = host, "198.51.100.1:4000"
		r.Header.Set("X-Forwarded-For", "10.1.2.3")
		r.Header.Set("X-Forwarded-Proto", "https")
		w := httptest.NewRecorder()
		protect(nil, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = address(r) })).ServeHTTP(w, r)
		if w.Code != want || want == 200 && got != "198.51.100.1" {
			t.Errorf("%s: %d from %q", host, w.Code, got)
		}
	}
}
