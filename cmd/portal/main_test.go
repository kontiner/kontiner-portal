package main

import (
	"bytes"
	"context"
	"encoding/pem"
	"flag"
	"io"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestListenOnlyOnLoopback(t *testing.T) {
	for addr, ok := range map[string]bool{
		"127.0.0.1:8080": true, "[::1]:8080": true, "127.0.0.2:0": true,
		"0.0.0.0:8080": false, ":8080": false, "[::]:8080": false,
		"192.168.1.5:8080": false, "localhost:8080": false, "127.0.0.1": false,
	} {
		if err := loopback(addr); (err == nil) != ok {
			t.Errorf("loopback(%q) = %v, want ok %v", addr, err, ok)
		}
	}
}

func TestRunRefusesBadOptions(t *testing.T) {
	for _, v := range []string{"PORTAL_SERVER", "PORTAL_CREDENTIALS", "PORTAL_DATA", "PORTAL_PROMETHEUS", "PORTAL_HOST", "PORTAL_ALLOW_FROM"} {
		t.Setenv(v, "")
	}
	dir := t.TempDir()
	master := []string{"--data", dir, "--server", "https://127.0.0.1:1", "--credentials"}
	for want, args := range map[string][]string{
		"--data is":       {},
		"--server and":    {"--data", dir},
		"loopback":        append(slices.Clone(master), "x", "--listen", "0.0.0.0:0"),
		"exclude each":    append(slices.Clone(master), "x", "--in-box", "--listen", "127.0.0.1:0"),
		"--prometheus":    append(slices.Clone(master), "x", "--prometheus", "127.0.0.1:9090"),
		"need each other": append(slices.Clone(master), "x", "--in-box", "--host", "portal.example.com"),
		"and --in-box":    append(slices.Clone(master), "x", "--host", "portal.example.com", "--allow-from", "10.0.0.0/8"),
		"address range":   append(slices.Clone(master), "x", "--in-box", "--host", "portal.example.com", "--allow-from", "10.0.0.0/8", "--allow-from", "x"),
		"no such file":    append(slices.Clone(master), t.TempDir()),
		"usage":           {"--data", dir, "reset-password"},
		"no such user":    {"--data", dir, "reset-password", "ghost"},
	} {
		if err := run(context.Background(), args, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("run(%q) = %v, want an error with %q", args, err, want)
		}
	}
}

func TestRelativeDataDirectory(t *testing.T) {
	t.Chdir(t.TempDir())
	database, _, err := open("data")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := os.Stat("data/portal.db"); err != nil {
		t.Error(err)
	}
}

func TestResetPassword(t *testing.T) {
	dir := t.TempDir()
	database, users, err := open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close() // stays open: the command works while the portal runs
	if _, err := users.FirstAdmin(context.Background()); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := run(context.Background(), []string{"--data", dir, "reset-password", "admin"}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	password := strings.TrimSpace(out.String()[strings.LastIndex(out.String(), ":")+1:])
	u, _, err := users.SignIn(context.Background(), "admin", password, "127.0.0.1")
	if err != nil || !u.MustChangePassword {
		t.Errorf("sign in with the new password: %+v %v", u, err)
	}
}

// The flag wins over the variable, and only a portal in a Box looks by itself.
func TestUsageSource(t *testing.T) {
	const none, given, looks = "none", "given", "looks"
	for _, c := range []struct {
		env  string
		args []string
		want string
	}{
		{"", nil, none},
		{"", []string{"--in-box"}, looks},
		{"", []string{"--in-box", "--prometheus", ""}, none},
		{"", []string{"--in-box", "--prometheus", "http://p:9090"}, given},
		{"", []string{"--prometheus", "http://p:9090"}, given},
		{"http://e:9090", nil, given},
		{"http://e:9090", []string{"--in-box"}, given},
		{"http://e:9090", []string{"--in-box", "--prometheus", ""}, none},
		{"not a url", []string{"--prometheus", "http://p:9090"}, given},
		{"not a url", []string{"--in-box"}, "error"},
	} {
		fs := flag.NewFlagSet("portal", flag.ContinueOnError)
		inBox, address := fs.Bool("in-box", false, ""), fs.String("prometheus", c.env, "")
		if err := fs.Parse(c.args); err != nil {
			t.Fatal(err)
		}
		s, err := usageSource(fs, *address, *inBox)
		got := none
		switch {
		case err != nil:
			got = "error"
		case s.Client() != nil:
			got = given
		case s.Looking():
			got = looks
		}
		if got != c.want {
			t.Errorf("%q %q: %s, not %s", c.env, c.args, got, c.want)
		}
	}
}

func TestFirstPassword(t *testing.T) {
	dir := t.TempDir()
	database, users, err := open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := users.FirstAdmin(t.Context()); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	args := []string{"--data", dir, "first-password"}
	if err := run(t.Context(), args, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, _, err := users.SignIn(t.Context(), "admin", strings.TrimSuffix(out.String(), "\n"), "127.0.0.1"); err != nil {
		t.Errorf("%q: %v", out.String(), err)
	}
	if _, err := users.ResetPassword(t.Context(), "admin"); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(dir + "/first-admin-password")
	if err := run(t.Context(), args, &out, io.Discard); err == nil || !strings.Contains(err.Error(), "already") {
		t.Errorf("after the change: %v", err)
	}
}

func TestExpiry(t *testing.T) {
	srv := httptest.NewUnstartedServer(nil)
	srv.StartTLS()
	defer srv.Close()
	file := t.TempDir() + "/client.crt"
	for _, c := range []struct {
		raw []byte
		ok  bool
	}{
		{pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), true},
		{pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("x")}), false},
		{[]byte("x"), false},
	} {
		if err := os.WriteFile(file, c.raw, 0o600); err != nil {
			t.Fatal(err)
		}
		if at, err := expiry(file); (err == nil) != c.ok || c.ok && !at.Equal(srv.Certificate().NotAfter) {
			t.Errorf("%.30q: %v %v", c.raw, at, err)
		}
	}
	if _, err := expiry(file + "x"); err == nil {
		t.Error("no file, but no error")
	}
}
