package main

import (
	"context"
	"io"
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
	t.Setenv("PORTAL_SERVER", "")
	t.Setenv("PORTAL_CREDENTIALS", "")
	for want, args := range map[string][]string{
		"required":     {},
		"loopback":     {"--server", "https://127.0.0.1:1", "--credentials", "x", "--listen", "0.0.0.0:0"},
		"no such file": {"--server", "https://127.0.0.1:1", "--credentials", t.TempDir()},
	} {
		if err := run(context.Background(), args, io.Discard); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("run(%q) = %v, want an error with %q", args, err, want)
		}
	}
}
