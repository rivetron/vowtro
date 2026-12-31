package api

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/rivetron/vowtro/internal/core"
)

// limiter counts calls per key in a fixed window. With a name, all copies of the web app count together in the database.
// Without one, or while the database does not answer, each copy counts its own in memory.
type limiter struct {
	max    int
	window time.Duration
	name   string
	core   *core.Core

	mu     sync.Mutex
	reset  time.Time
	counts map[string]int
}

func newLimiter(max int, window time.Duration) *limiter {
	return &limiter{max: max, window: window, counts: map[string]int{}}
}

func (l *limiter) together(c *core.Core, name string) *limiter {
	l.core, l.name = c, name
	return l
}

func (l *limiter) allow(key string) bool {
	// A flood from one place stops here, and never reaches the database.
	if !l.add(key) {
		return false
	}
	n, ok := l.shared(key, 1)
	return !ok || n <= l.max
}

// spent says whether a key has used up its calls, without counting one.
func (l *limiter) spent(key string) bool {
	l.mu.Lock()
	here := time.Now().Before(l.reset) && l.counts[key] >= l.max
	l.mu.Unlock()
	if here {
		return true
	}
	n, ok := l.shared(key, 0)
	return ok && n >= l.max
}

func (l *limiter) add(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now := time.Now(); now.After(l.reset) {
		l.reset = now.Add(l.window)
		clear(l.counts)
	}
	l.counts[key]++
	return l.counts[key] <= l.max
}

func (l *limiter) shared(key string, add int) (int, bool) {
	if l.name == "" {
		return 0, false
	}
	// Not the caller's own context: hanging up early must not make a try free.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	n, err := l.core.CountTry(ctx, l.name, key, add, l.window)
	return n, err == nil
}

// clientIP names who is calling, for counting. It trusts X-Forwarded-For only behind a proxy, and only the entry that proxy added.
func (a *api) clientIP(r *http.Request) string {
	address := r.RemoteAddr
	if host, _, err := net.SplitHostPort(address); err == nil {
		address = host
	}
	if a.cfg.TrustProxy {
		if all := r.Header.Values("X-Forwarded-For"); len(all) > 0 {
			last := all[len(all)-1]
			address = strings.TrimSpace(last[strings.LastIndex(last, ",")+1:])
		}
	}
	ip, err := netip.ParseAddr(address)
	if err != nil {
		return address
	}
	// One customer of an internet provider gets a whole /64 of IPv6 addresses, so they count as one.
	if ip = ip.Unmap(); ip.Is6() {
		if network, err := ip.WithZone("").Prefix(64); err == nil {
			return network.String()
		}
	}
	return ip.String()
}
