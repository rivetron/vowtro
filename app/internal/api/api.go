// Package api serves the JSON API, the MCP endpoint and the built web app.
package api

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/rivetron/vowtro/internal/config"
	"github.com/rivetron/vowtro/internal/core"
	"github.com/rivetron/vowtro/internal/mcpserver"
)

// openAPI describes what an API key can do. A test checks it against the routes.
//
//go:embed openapi.json
var openAPI []byte

type api struct {
	core    *core.Core
	cfg     config.Config
	log     *slog.Logger
	version string
	// Sign-in tries are counted per address and, more loosely, per account, so that a stranger
	// cannot easily lock someone out.
	signIns  *limiter
	accounts *limiter
	// codes counts wrong second steps per account. Only someone with the right password gets that far.
	codes   *limiter
	public  *limiter
	choices *limiter
	// consents counts answers per address on the internet, and mails counts emails per person.
	consents *limiter
	mails    *limiter
	// providers counts trips to the company's sign-in provider.
	providers *limiter
}

// caller is a signed-in person or an API key.
type caller struct {
	user  *core.User
	key   *core.APIKey
	token string
	// panel is set for someone using Vowtro inside the customer's own platform.
	panel *core.PanelSession
}

func (c caller) actor() core.Actor {
	if c.panel != nil {
		return core.Actor{ID: c.user.ID, Name: c.user.Name + " in " + c.panel.Platform}
	}
	if c.user != nil {
		return core.Actor{ID: c.user.ID, Name: c.user.Name}
	}
	return core.Actor{Name: "API key " + c.key.Name}
}

type handler func(r *http.Request, who caller) (any, error)

// access says who may call a route: a role, an API key scope, or either.
type access struct {
	role   string
	scope  string
	module string
	// early routes are about someone's own account. They also work before two-step sign-in is set up, but never
	// in the panel.
	early bool
	// panel routes only work in the panel.
	panel bool
	// person routes only work in a panel about one person, and nothing else works there.
	person bool
}

func New(c *core.Core, cfg config.Config, web fs.FS, version string, log *slog.Logger) http.Handler {
	a := &api{core: c, cfg: cfg, log: log, version: version,
		signIns:  newLimiter(20, 15*time.Minute).together(c, "sign-in"),
		accounts: newLimiter(50, 15*time.Minute).together(c, "account"),
		codes:    newLimiter(10, 15*time.Minute).together(c, "code"),
		public:   newLimiter(10, time.Hour).together(c, "request"),
		consents: newLimiter(60, time.Hour).together(c, "consent"),
		mails:    newLimiter(3, 24*time.Hour).together(c, "mail"),
		// A whole office can share one address. These two only keep a page from being flooded, so memory will do.
		choices: newLimiter(300, time.Hour), providers: newLimiter(60, 15*time.Minute)}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if c.Ping(ctx) != nil {
			http.Error(w, "database not reachable", http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte("ok"))
	})
	// For a monitoring tool. It is not part of readyz, because taking the pages away would not start the worker again.
	mux.HandleFunc("GET /workz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		switch waits, err := c.WorkWaits(ctx); {
		case err != nil:
			http.Error(w, "database not reachable", http.StatusServiceUnavailable)
		case waits > 0:
			http.Error(w, "work that is due has been waiting for more than ten minutes; is the worker running?", http.StatusServiceUnavailable)
		default:
			w.Write([]byte("ok"))
		}
	})
	a.routes(mux)
	mux.HandleFunc("GET /api/v1/openapi.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		// Tools that draw documentation run in the browser, on other sites.
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Write(openAPI)
	})
	mux.HandleFunc("GET /api/v1/tea", func(w http.ResponseWriter, _ *http.Request) {
		a.fail(w, &core.Error{Status: http.StatusTeapot, Message: "I am a teapot. I also forgot who asked, as promised."})
	})
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) { a.fail(w, core.ErrNotFound) })
	mux.Handle("/mcp", a.assistant(mcpserver.Handler(c, version)))
	mux.Handle("/", serveWeb(web))

	// Banner choices come from the customer's own websites. The handler checks which ones.
	crossOrigin := http.NewCrossOriginProtection()
	crossOrigin.AddInsecureBypassPattern("POST " + choicesPath)
	return a.recoverPanics(a.headers(crossOrigin.Handler(mux)))
}

func (a *api) handle(mux *http.ServeMux, pattern string, need access, h handler) {
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		who, err := a.authorize(r, need)
		if err != nil {
			a.fail(w, err)
			return
		}
		out, err := h(r, who)
		if err != nil {
			a.fail(w, err)
			return
		}
		if f, ok := out.(core.File); ok {
			sendFile(w, f)
			return
		}
		a.reply(w, http.StatusOK, out)
	})
}

// sendFile always saves the file. Opening it here would run it as a page of ours.
func sendFile(w http.ResponseWriter, f core.File) {
	w.Header().Set("Content-Type", f.Type)
	w.Header().Set("Content-Disposition", `attachment; filename="`+f.Name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(f.Body)
}

// download serves a file. It is built in memory first, so an error is never mistaken for a short file.
func (a *api) download(mux *http.ServeMux, pattern string, need access, name string, build func(*http.Request, io.Writer) error) {
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		_, err := a.authorize(r, need)
		var file bytes.Buffer
		if err == nil {
			err = build(r, &file)
		}
		if err != nil {
			a.fail(w, err)
			return
		}
		sendFile(w, core.File{Name: name, Type: "text/csv; charset=utf-8", Body: file.Bytes()})
	})
}

var (
	errSignIn    = &core.Error{Status: http.StatusUnauthorized, Message: "sign in first"}
	errKey       = &core.Error{Status: http.StatusUnauthorized, Message: "the API key is wrong or was revoked"}
	errForbidden = &core.Error{Status: http.StatusForbidden, Message: "you do not have permission to do this"}
	errNoKeys    = &core.Error{Status: http.StatusForbidden, Message: "API keys cannot do this; a person has to sign in"}
	errPanel     = &core.Error{Status: http.StatusUnauthorized, Message: "this panel has ended; open it again"}
	errTooMany   = &core.Error{Status: http.StatusTooManyRequests, Message: "too many tries; wait a while"}
)

func (a *api) authorize(r *http.Request, need access) (caller, error) {
	var who caller
	secret, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if ok && core.IsPanelToken(secret) {
		var err error
		if who, err = a.panelCaller(r, secret); err != nil {
			return who, err
		}
		if who.panel.AboutPerson != need.person {
			return who, errForbidden
		}
		if !need.panel && (need.role == "" || need.early || !core.RoleAtLeast(who.user.Role, need.role)) {
			return who, errForbidden
		}
	} else if ok {
		key, err := a.core.FindKey(r.Context(), secret)
		if errors.Is(err, core.ErrNotFound) {
			return who, errKey
		}
		if err != nil {
			return who, err
		}
		if need.scope == "" {
			return who, errNoKeys
		}
		if !slices.Contains(key.Scopes, need.scope) {
			return who, &core.Error{Status: http.StatusForbidden, Message: "this key does not have the permission " + need.scope}
		}
		who.key = &key
	} else {
		user, token, err := a.session(r)
		if err != nil {
			return who, err
		}
		if user == nil {
			return who, errSignIn
		}
		if need.role == "" || !core.RoleAtLeast(user.Role, need.role) {
			return who, errForbidden
		}
		if !need.early && !user.TwoStep && a.core.NeedsTwoStep(*user) {
			return who, core.ErrTwoStepMissing
		}
		who.user, who.token = user, token
	}
	return who, a.moduleOn(r.Context(), need.module)
}

func (a *api) panelCaller(r *http.Request, token string) (caller, error) {
	user, panel, err := a.core.PanelUser(r.Context(), token)
	if errors.Is(err, core.ErrNotFound) {
		return caller{}, errPanel
	}
	if err != nil {
		return caller{}, err
	}
	return caller{user: &user, panel: &panel, token: token}, a.moduleOn(r.Context(), "panel")
}

func (a *api) moduleOn(ctx context.Context, module string) error {
	if module == "" {
		return nil
	}
	return a.core.CheckModule(ctx, module)
}

func (a *api) assistant(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := a.authorize(r, access{scope: "ai:read", module: "ai"}); err != nil {
			w.Header().Set("WWW-Authenticate", "Bearer")
			a.fail(w, err)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *api) cookieName() string {
	if a.cfg.SecureCookies {
		return "__Host-vowtro"
	}
	return "vowtro"
}

func (a *api) setCookie(w http.ResponseWriter, name, value string, life time.Duration) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: int(life.Seconds()),
		HttpOnly: true, Secure: a.cfg.SecureCookies, SameSite: http.SameSiteLaxMode})
}

// session returns no user when nobody is signed in.
func (a *api) session(r *http.Request) (*core.User, string, error) {
	cookie, err := r.Cookie(a.cookieName())
	if err != nil {
		return nil, "", nil
	}
	user, err := a.core.SessionUser(r.Context(), cookie.Value)
	if errors.Is(err, core.ErrNotFound) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	return &user, cookie.Value, nil
}

func (a *api) reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if body == nil {
		body = map[string]bool{"ok": true}
	}
	b, err := json.Marshal(body)
	if err != nil {
		a.log.Error("encoding a response", "error", err)
		status, b = http.StatusInternalServerError, []byte(`{"error":"something went wrong"}`)
	}
	w.WriteHeader(status)
	w.Write(b)
}

func (a *api) fail(w http.ResponseWriter, err error) {
	if e, ok := errors.AsType[*core.Error](err); ok {
		body := map[string]string{"error": e.Message}
		if e.Code != "" {
			body["code"] = e.Code
		}
		a.reply(w, e.Status, body)
		return
	}
	a.log.Error("request failed", "error", err)
	a.reply(w, http.StatusInternalServerError, map[string]string{"error": "something went wrong; the server log has the details"})
}

var errTooLong = &core.Error{Status: http.StatusRequestEntityTooLarge, Message: "this is too long; send it in smaller parts"}

func read[T any](r *http.Request) (T, error) {
	var in T
	d := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	d.DisallowUnknownFields()
	if err := d.Decode(&in); err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			return in, errTooLong
		}
		message := "the request body is not valid JSON"
		if strings.Contains(err.Error(), "unknown field") {
			message = strings.TrimPrefix(err.Error(), "json: ")
		}
		return in, &core.Error{Status: http.StatusBadRequest, Message: message}
	}
	return in, nil
}

func (a *api) headers(next http.Handler) http.Handler {
	const csp = "default-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors "
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		ancestors := "'none'"
		// A person's own choices are never shown inside another site.
		if r.URL.Path == "/request" || r.URL.Path == "/agree" {
			ancestors = a.cfg.FrameAncestors
		}
		if r.URL.Path == "/panel" {
			sites, err := a.core.PanelSites(r.Context())
			if err != nil {
				a.log.Error("reading which platforms may show the panel", "error", err)
			}
			if len(sites) > 0 {
				ancestors = strings.Join(sites, " ")
			}
		}
		h.Set("Content-Security-Policy", csp+ancestors)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if a.cfg.SecureCookies {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

func (a *api) recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if p := recover(); p != nil {
				if p == http.ErrAbortHandler {
					panic(p)
				}
				a.log.Error("panic", "method", r.Method, "path", r.URL.Path, "panic", p)
				a.reply(w, http.StatusInternalServerError, map[string]string{"error": "something went wrong"})
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// serveWeb serves the built app. Unknown paths get index.html, because the app does its own routing.
func serveWeb(web fs.FS) http.Handler {
	files := http.FileServerFS(web)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if info, err := fs.Stat(web, name); err == nil && !info.IsDir() {
			if strings.HasPrefix(name, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			// Customers' websites load these by a fixed name, so an update has to reach them.
			if name == "banner.js" || name == "consent.js" || name == "panel.js" {
				w.Header().Set("Cache-Control", "public, max-age=300")
			}
			files.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(name, "assets/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, web, "index.html")
	})
}
