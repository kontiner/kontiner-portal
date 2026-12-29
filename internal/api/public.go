package api

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
)

// Public is how the portal is opened from other computers: through the
// cluster's Ingress controller, which ends HTTPS and tells the client's address.
type Public struct {
	Host  string // of the Ingress
	Allow []netip.Prefix
}

// NewPublic checks the host name and the address ranges, such as 10.0.0.0/8 or
// one address.
func NewPublic(host string, allow []string) (*Public, error) {
	host = strings.ToLower(host)
	if host == "" || strings.ContainsAny(host, ":/ ") || localHost(host) {
		return nil, errors.New("the host must be a name such as portal.example.com, without a port")
	}
	p := &Public{Host: host}
	for _, a := range allow {
		prefix, err := netip.ParsePrefix(a)
		if addr, aerr := netip.ParseAddr(a); aerr == nil && addr.Zone() == "" {
			prefix, err = netip.PrefixFrom(addr, addr.BitLen()), nil
		}
		if err != nil || prefix.Addr().Is4In6() {
			return nil, errors.New("not an address range such as 10.0.0.0/8: " + a)
		}
		p.Allow = append(p.Allow, prefix.Masked())
	}
	if len(p.Allow) == 0 {
		return nil, errors.New("no address range may use the portal")
	}
	return p, nil
}

// admit returns the request with the address of the real client, or says why it
// is refused. Without an Ingress, or through kt port-forward, only this
// computer's own names are served, so that a website cannot point its own name
// at 127.0.0.1 and call the portal through the user's browser.
func (p *Public) admit(r *http.Request) (_ *http.Request, refused string) {
	forwarded := r.Header.Values("X-Forwarded-For")
	if localHost(r.Host) {
		if p != nil && len(forwarded) > 0 { // the Ingress never serves this name
			return nil, "open the portal at its own address"
		}
		return r, ""
	}
	if p == nil {
		return nil, "open the portal at localhost or 127.0.0.1"
	}
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if !strings.EqualFold(host, p.Host) {
		return nil, "open the portal at its own address"
	}
	if r.Header.Get("X-Forwarded-Proto") != "https" {
		return nil, "open the portal with https"
	}
	// The controller replaces what the client sent, and adds the address that it
	// saw at the end.
	last := ""
	if len(forwarded) > 0 {
		all := strings.Split(forwarded[len(forwarded)-1], ",")
		last = strings.TrimSpace(all[len(all)-1])
	}
	client, err := netip.ParseAddr(last)
	client = client.Unmap().WithZone("")
	if err != nil || !slices.ContainsFunc(p.Allow, func(a netip.Prefix) bool { return a.Contains(client) }) {
		return nil, "the portal does not accept connections from your address"
	}
	r = r.Clone(r.Context())
	r.RemoteAddr = net.JoinHostPort(client.String(), "0") // for the activity log and the sign-in delay
	return r, ""
}
