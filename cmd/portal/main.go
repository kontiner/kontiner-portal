// Command portal serves the Kontiner web portal: a JSON API over the
// Kontiner SDK, and the web app that uses it.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/api"
	"github.com/savana-id/kontiner-portal/web"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stderr); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, "portal:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stderr io.Writer) error {
	fs := flag.NewFlagSet("portal", flag.ContinueOnError)
	fs.SetOutput(stderr)
	listen := fs.String("listen", "127.0.0.1:8080", "address to listen on; only a loopback address until the portal has sign-in")
	server := fs.String("server", os.Getenv("PORTAL_SERVER"), "URL of the Kontiner master, https://HOST:PORT (PORTAL_SERVER)")
	creds := fs.String("credentials", os.Getenv("PORTAL_CREDENTIALS"), "directory with ca.crt, client.crt, and client.key of an operator (PORTAL_CREDENTIALS)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *server == "" || *creds == "" {
		return errors.New("--server and --credentials are required")
	}
	if err := loopback(*listen); err != nil {
		return err
	}
	cfg, err := sdk.ConfigFromFiles(*server, *creds+"/ca.crt", *creds+"/client.crt", *creds+"/client.key")
	if err != nil {
		return err
	}
	// The page asks again every few seconds, so fail soon instead of retrying.
	cfg.Timeout, cfg.Retries, cfg.UserAgent = 10*time.Second, -1, "kontiner-portal"
	client, err := sdk.New(cfg)
	if err != nil {
		return err
	}
	app, err := web.Files()
	if err != nil {
		return err
	}

	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           api.New(client, app),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	log.Printf("portal: listening on http://%s", ln.Addr())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	shut, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shut)
}

// loopback refuses an address that other hosts can reach. The portal acts as
// a cluster operator and has no sign-in yet.
func loopback(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("--listen: %w", err)
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("--listen %s: only a loopback address such as 127.0.0.1 is allowed until the portal has sign-in", addr)
	}
	return nil
}
