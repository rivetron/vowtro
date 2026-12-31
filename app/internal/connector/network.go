package connector

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"syscall"
	"time"
)

type network struct {
	allowPrivate bool
	bridge       Bridge
}

var (
	// Cloud providers hand out server credentials at these, outside the link-local range.
	credentials = []netip.Addr{
		netip.MustParseAddr("100.100.100.200"), netip.MustParseAddr("168.63.129.16"), netip.MustParseAddr("192.0.0.192"),
		netip.MustParseAddr("fd00:ec2::254"), netip.MustParseAddr("fd20:ce::254"),
	}
	// Ranges that are not on the public internet and that the netip package does not call private.
	reserved = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
		netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("64:ff9b:1::/48"),
	}
	// An IPv4 address can travel inside one of these.
	nat64 = netip.MustParsePrefix("64:ff9b::/96")
)

// check runs after DNS resolution, on the address actually dialled, so a hostname cannot hide one.
func (n network) check(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	ip := ap.Addr().Unmap()
	if nat64.Contains(ip) {
		b := ip.As16()
		ip = netip.AddrFrom4([4]byte(b[12:]))
	}
	// Link-local addresses serve cloud credentials, so they are never allowed.
	if ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() || slices.Contains(credentials, ip) {
		return fmt.Errorf("address %s is not allowed", ip)
	}
	if !n.allowPrivate && (ip.IsPrivate() || ip.IsLoopback() || slices.ContainsFunc(reserved, func(p netip.Prefix) bool { return p.Contains(ip) })) {
		return fmt.Errorf("private address %s is not allowed on this instance", ip)
	}
	return nil
}

func (n network) dial(ctx context.Context, proto, addr string) (net.Conn, error) {
	d := net.Dialer{Timeout: 10 * time.Second, Control: n.check}
	return d.DialContext(ctx, proto, addr)
}

func (n network) client() *http.Client {
	return &http.Client{
		Timeout:   30 * time.Second,
		Transport: &http.Transport{DialContext: n.dial, TLSHandshakeTimeout: 10 * time.Second, DisableKeepAlives: true},
		// Following a redirect could send credentials to another host.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// Client is for other outgoing calls that need the same address rules.
func Client(allowPrivate bool) *http.Client { return network{allowPrivate: allowPrivate}.client() }

func CheckURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return errors.New("must be a full http or https address")
	}
	if u.User != nil {
		return errors.New("put credentials in headers, not in the address")
	}
	return nil
}

// CheckTarget is CheckURL for an address Vowtro will call. An instance that may not reach private networks
// calls over the internet, so there it has to be encrypted.
func CheckTarget(raw string, allowPrivate bool) error {
	if err := CheckURL(raw); err != nil {
		return err
	}
	if !allowPrivate && !strings.HasPrefix(strings.ToLower(raw), "https://") {
		return errors.New("must start with https on this instance")
	}
	return nil
}

func readBody(r *http.Response) ([]byte, error) {
	defer r.Body.Close()
	return io.ReadAll(io.LimitReader(r.Body, 4<<20))
}

// withoutURL drops the address from client errors, because it can contain the person's email.
func withoutURL(err error) error {
	if u, ok := errors.AsType[*url.Error](err); ok {
		return u.Err
	}
	return err
}
