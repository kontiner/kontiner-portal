// Command portal serves the Kontiner web portal: a JSON API over the
// Kontiner SDK, and the web app that uses it.
package main

import (
	"context"
	"crypto/x509"
	"database/sql"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/alerts"
	"github.com/savana-id/kontiner-portal/internal/api"
	"github.com/savana-id/kontiner-portal/internal/audit"
	"github.com/savana-id/kontiner-portal/internal/auth"
	"github.com/savana-id/kontiner-portal/internal/db"
	"github.com/savana-id/kontiner-portal/internal/prometheus"
	"github.com/savana-id/kontiner-portal/web"
)

// version is set by make build VERSION=X.Y.Z, as in the release.
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout, os.Stderr); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, "portal:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("portal", flag.ContinueOnError)
	fs.SetOutput(stderr)
	listen := fs.String("listen", "127.0.0.1:8080", "address to listen on; only a loopback address for now")
	inBox := fs.Bool("in-box", false, "the portal runs in a Box of its own, which only kt port-forward reaches: listen on every address, on port 8080")
	server := fs.String("server", os.Getenv("PORTAL_SERVER"), "URL of the Kontiner master, https://HOST:PORT (PORTAL_SERVER)")
	creds := fs.String("credentials", os.Getenv("PORTAL_CREDENTIALS"), "directory with ca.crt, client.crt, and client.key of an operator (PORTAL_CREDENTIALS)")
	data := fs.String("data", os.Getenv("PORTAL_DATA"), "directory for the portal's database and signing key (PORTAL_DATA)")
	promURL := fs.String("prometheus", os.Getenv("PORTAL_PROMETHEUS"), "URL of the Prometheus of kt setup monitoring, for usage history (PORTAL_PROMETHEUS); with --in-box the portal finds it by itself, unless this is \"\"")
	host := fs.String("host", os.Getenv("PORTAL_HOST"), "with --in-box: host name of the Ingress that serves the portal over HTTPS (PORTAL_HOST)")
	allow := strings.FieldsFunc(os.Getenv("PORTAL_ALLOW_FROM"), func(r rune) bool { return r == ',' || r == ' ' })
	given := false
	fs.Func("allow-from", "with --host: `RANGE` of addresses that may use the portal, such as 10.0.0.0/8; repeatable (PORTAL_ALLOW_FROM, with commas)", func(v string) error {
		if !given {
			allow, given = nil, true
		}
		allow = append(allow, v)
		return nil
	})
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 1 && fs.Arg(0) == "version" {
		fmt.Fprintln(stdout, version)
		return nil
	}
	if *data == "" {
		return errors.New("--data is required")
	}
	if fs.NArg() > 0 {
		return command(ctx, *data, fs.Args(), stdout)
	}
	if *server == "" || *creds == "" {
		return errors.New("--server and --credentials are required")
	}
	if *inBox {
		if err := everywhere(fs, listen); err != nil {
			return err
		}
	} else if err := loopback(*listen); err != nil {
		return err
	}
	public, err := publicAccess(*host, allow, *inBox)
	if err != nil {
		return err
	}
	history, err := usageSource(fs, *promURL, *inBox)
	if err != nil {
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
	expires, err := expiry(*creds + "/client.crt")
	if err != nil {
		return err
	}
	if left := time.Until(expires); left < 60*24*time.Hour {
		log.Printf("portal: its certificate expires %s: run kt setup portal again to renew it", expires.Format(time.DateOnly))
	}
	app, err := web.Files()
	if err != nil {
		return err
	}

	database, users, err := open(*data)
	if err != nil {
		return err
	}
	defer database.Close()
	if path, err := users.FirstAdmin(ctx); err != nil {
		return err
	} else if path != "" {
		log.Printf("portal: created the user admin; its first password is in %s", path)
	}

	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	activity := audit.Log{DB: database}
	go history.Find(ctx, 30*time.Second, 5*time.Second)
	warn := alerts.New(database, client, expires)
	go warn.Run(ctx)
	go api.Follow(ctx, client, activity, 2*time.Second)
	srv := &http.Server{
		Handler:           api.New(api.Config{Cluster: client, App: app, Auth: users, Log: activity, History: history, Public: public, Expires: expires, Alerts: warn, Server: *server}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	log.Printf("portal: version %s, listening on http://%s", version, ln.Addr())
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

// expiry returns when a certificate expires.
func expiry(file string) (time.Time, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return time.Time{}, err
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		return time.Time{}, fmt.Errorf("%s has no certificate", file)
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return time.Time{}, fmt.Errorf("%s: %w", file, err)
	}
	return cert.NotAfter, nil
}

// publicAccess returns who may open the portal through an Ingress, or nil
// without one.
func publicAccess(host string, allow []string, inBox bool) (*api.Public, error) {
	if host == "" && len(allow) == 0 {
		return nil, nil
	}
	if !inBox || host == "" || len(allow) == 0 {
		return nil, errors.New("--host and --allow-from need each other and --in-box")
	}
	p, err := api.NewPublic(host, allow)
	if err != nil {
		return nil, fmt.Errorf("--host and --allow-from: %w", err)
	}
	return p, nil
}

// usageSource returns where the usage history comes from: the address that the
// user gave, or else, in a Box, the Prometheus of the cluster once it is there.
// Outside the cluster its name could be someone else's, so it is not looked for.
func usageSource(fs *flag.FlagSet, address string, inBox bool) (*prometheus.Source, error) {
	if address != "" {
		c, err := prometheus.New(address)
		if err != nil {
			return nil, fmt.Errorf("--prometheus: %w", err)
		}
		return prometheus.Given(c), nil
	}
	off := false // --prometheus ""
	fs.Visit(func(f *flag.Flag) { off = off || f.Name == "prometheus" })
	if off || !inBox {
		return nil, nil
	}
	return prometheus.Lookout(prometheus.InCluster), nil
}

// everywhere makes the portal listen on every address of its instance, which
// is where kt port-forward connects. Kontiner lets nothing else outside the
// Box connect there, as long as no Service opens it.
func everywhere(fs *flag.FlagSet, listen *string) error {
	set := false
	fs.Visit(func(f *flag.Flag) { set = set || f.Name == "listen" })
	if set {
		return errors.New("--in-box and --listen exclude each other")
	}
	*listen = ":8080"
	return nil
}

func open(dir string) (*sql.DB, *auth.Service, error) {
	database, err := db.Open(dir)
	if err != nil {
		return nil, nil, err
	}
	users, err := auth.New(database, dir, nil)
	if err != nil {
		database.Close()
		return nil, nil, err
	}
	return database, users, nil
}

// command runs what follows the flags. Both work while the portal runs.
func command(ctx context.Context, dir string, args []string, stdout io.Writer) error {
	if len(args) != 1 || args[0] != "first-password" {
		return resetPassword(ctx, dir, args, stdout)
	}
	// Only the password, for kt setup portal. The portal does not log it, as
	// logs are shipped to Loki.
	password, err := auth.FirstPassword(dir)
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("the first password was changed already")
	}
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, password)
	return nil
}

// resetPassword is `portal --data DIR reset-password NAME`, for a lost admin
// password.
func resetPassword(ctx context.Context, dir string, args []string, stdout io.Writer) error {
	if len(args) != 2 || args[0] != "reset-password" {
		return errors.New("usage: portal --data DIR first-password | reset-password NAME")
	}
	database, users, err := open(dir)
	if err != nil {
		return err
	}
	defer database.Close()
	password, err := users.ResetPassword(ctx, args[1])
	if err != nil {
		return err
	}
	audit.Log{DB: database}.Add(ctx, audit.Entry{At: time.Now(), User: "server command", Action: "reset password", Target: args[1], Result: "done"})
	fmt.Fprintf(stdout, "New password for %s, to be changed at the next sign-in: %s\n", args[1], password)
	return nil
}

// loopback refuses an address that other hosts can reach: the portal serves
// plain HTTP and does not check client addresses yet (phase 8 of the plan).
func loopback(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("--listen: %w", err)
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("--listen %s: only a loopback address such as 127.0.0.1 is allowed for now", addr)
	}
	return nil
}
