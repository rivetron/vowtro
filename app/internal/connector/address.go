package connector

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// address is a connection address that Vowtro has read itself. Drivers get its parts, never the text, because some of
// their own options would let the server at the other end read files here.
type address struct {
	scheme, user, password, host, port, path string
	// options holds what comes after the question mark, except for tls.
	options map[string]string
	// tls is empty (not encrypted), "true", or "skip-verify" (encrypted without checking the certificate).
	tls string
}

// readAddress takes the kind of database for its example and usual port. Only the named options are allowed.
func (n network) readAddress(dsn string, k Kind, allowed ...string) (address, error) {
	bad := fmt.Errorf("write the address like this: %s (in a password, write / as %%2F, @ as %%40 and # as %%23)", k.Address)
	// The parser's own error repeats the address, and with it the password.
	u, err := url.Parse(strings.TrimSpace(dsn))
	if err != nil || u.Hostname() == "" || !slices.Contains(k.Schemes, strings.ToLower(u.Scheme)) {
		return address{}, bad
	}
	a := address{scheme: strings.ToLower(u.Scheme), user: u.User.Username(), host: u.Hostname(), port: u.Port(),
		path: strings.Trim(u.Path, "/"), options: map[string]string{}}
	a.password, _ = u.User.Password()
	if a.port == "" {
		a.port = k.Port
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return address{}, bad
	}
	for name, values := range query {
		switch {
		case name == "tls":
			switch strings.ToLower(values[0]) {
			case "true", "skip-verify":
				a.tls = strings.ToLower(values[0])
			case "false":
			default:
				return address{}, errors.New("tls must be true, skip-verify or false")
			}
		case slices.Contains(allowed, name):
			a.options[name] = values[0]
		default:
			return address{}, fmt.Errorf("the connection address cannot use %q; allowed after the question mark: %s", name,
				strings.Join(append([]string{"tls"}, allowed...), ", "))
		}
	}
	if k.cloud {
		a.tls = "true"
	}
	if !n.allowPrivate && a.tls == "" {
		return address{}, errors.New("add ?tls=true to the connection address, or ?tls=skip-verify, so that it is encrypted")
	}
	return a, nil
}

func (a address) hostPort() string { return net.JoinHostPort(a.host, a.port) }

// server names the machine, so that two addresses can be compared.
func (a address) server() string {
	if a.port == "" {
		return strings.ToLower(a.host)
	}
	return net.JoinHostPort(strings.ToLower(a.host), a.port)
}

func (a address) tlsConfig() *tls.Config {
	if a.tls == "" {
		return nil
	}
	// The person who wrote the address asked for this, for servers with a certificate of their own.
	return &tls.Config{ServerName: a.host, MinVersion: tls.VersionTLS12, InsecureSkipVerify: a.tls == "skip-verify"} // #nosec G402
}

// web is the same server for systems that speak HTTP.
func (a address) web() string {
	if a.tls == "" {
		return "http://" + a.hostPort()
	}
	return "https://" + a.hostPort()
}

// webClient keeps connections, because one step can make many small calls. Close it when done.
func (n network) webClient(a address) *http.Client {
	c := n.client()
	t := c.Transport.(*http.Transport)
	t.TLSClientConfig, t.DisableKeepAlives, t.MaxIdleConnsPerHost = a.tlsConfig(), false, 4
	return c
}

// plain says in a sentence why nothing answered, and never repeats the address.
func (a address) plain(err error) error {
	if err == nil {
		return nil
	}
	if e := unreachable(err, a.host, a.port); e != nil {
		return e
	}
	return withoutURL(err)
}

// dialer gives a driver Vowtro's own way of opening connections, with its rules about addresses.
type dialer func(ctx context.Context, proto, addr string) (net.Conn, error)

func (d dialer) DialContext(ctx context.Context, proto, addr string) (net.Conn, error) {
	return d(ctx, proto, addr)
}
