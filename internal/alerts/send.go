package alerts

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// tlsConfig trusts the system's certificates; tests replace it.
var tlsConfig = func(host string) *tls.Config { return &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12} }

var names = map[string]string{NodeSilent: "Node %s stopped reporting", NodeDisk: "The disk of node %s is almost full",
	Certificate:    "The certificate of the %s expires",
	WorkloadReady:  "Workload %s has too few ready instances",
	WorkloadMemory: "Workload %s is near its memory limit",
	RolloutFailed:  "The rollout of Box %s failed",
	WorkloadOOM:    "Workload %s ran out of memory",
}

// subject and body are the text of an email.
func (m Message) subject() string {
	if m.Event == "test" {
		return "Kontiner: test message"
	}
	state := "PROBLEM"
	if m.Event == "ended" {
		state = "RESOLVED"
	}
	return "Kontiner " + state + ": " + fmt.Sprintf(names[m.Kind], m.Target)
}

func (m Message) body() string {
	const layout = "2006-01-02 15:04:05 UTC"
	s := m.Detail + "\n"
	switch m.Event {
	case "started":
		s += "\nNoticed: " + m.StartedAt.UTC().Format(layout) + "\nAnother message follows when this ends.\n"
	case "ended":
		s += "\nNoticed: " + m.StartedAt.UTC().Format(layout) + "\nEnded: " + m.At.UTC().Format(layout) + "\n"
	}
	return s
}

func sendEmail(ctx context.Context, set Settings, m Message) error {
	c := set.Mail
	at := net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", at)
	if err != nil {
		return err
	}
	defer conn.Close()
	if end, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(end)
	}
	if c.Security == TLS {
		conn = tls.Client(conn, tlsConfig(c.Host))
	}
	client, err := smtp.NewClient(conn, c.Host)
	if err != nil {
		return err
	}
	if c.Security == StartTLS {
		if err := client.StartTLS(tlsConfig(c.Host)); err != nil {
			return fmt.Errorf("STARTTLS: %w", err)
		}
	}
	if c.User != "" {
		if err := client.Auth(smtp.PlainAuth("", c.User, c.Password, c.Host)); err != nil {
			return errors.New("the mail server refused the user or the password")
		}
	}
	if err := client.Mail(c.From); err != nil {
		return err
	}
	for _, to := range c.To {
		if err := client.Rcpt(to); err != nil {
			return fmt.Errorf("%s: %w", to, err)
		}
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	var b bytes.Buffer
	_, domain, _ := strings.Cut(c.From, "@")
	for _, h := range [][2]string{{"From", c.From}, {"To", strings.Join(c.To, ", ")}, {"Subject", mime.QEncoding.Encode("utf-8", m.subject())},
		{"Date", m.At.Format(time.RFC1123Z)}, {"Message-ID", "<" + m.ID + "@" + domain + ">"}, {"Auto-Submitted", "auto-generated"},
		{"MIME-Version", "1.0"}, {"Content-Type", "text/plain; charset=utf-8"}, {"Content-Transfer-Encoding", "quoted-printable"}} {
		fmt.Fprintf(&b, "%s: %s\r\n", h[0], h[1])
	}
	b.WriteString("\r\n")
	q := quotedprintable.NewWriter(&b)
	_, _ = io.WriteString(q, strings.ReplaceAll(m.body(), "\n", "\r\n"))
	_ = q.Close()
	if _, err := w.Write(b.Bytes()); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	_ = client.Quit() // the server has the message already
	return nil
}

// webClient does not follow redirects: the message goes where the admin said.
var webClient = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func sendWebhook(ctx context.Context, set Settings, m Message) error {
	body, err := json.Marshal(m)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, set.Webhook, bytes.NewReader(body))
	if err != nil {
		return errors.New("the address is not valid")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "kontiner-portal")
	resp, err := webClient.Do(req)
	if err != nil {
		if ue := (*url.Error)(nil); errors.As(err, &ue) {
			err = ue.Err // without the URL, which may hold a key
		}
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("the receiver answered %d", resp.StatusCode)
	}
	return nil
}
