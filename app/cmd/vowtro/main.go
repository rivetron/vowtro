// Command vowtro is the whole product: web app, API and background worker.
package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/errgroup"

	"github.com/rivetron/vowtro/internal/analytics"
	"github.com/rivetron/vowtro/internal/api"
	"github.com/rivetron/vowtro/internal/backup"
	"github.com/rivetron/vowtro/internal/config"
	"github.com/rivetron/vowtro/internal/core"
	"github.com/rivetron/vowtro/internal/metrics"
	"github.com/rivetron/vowtro/internal/store"
	"github.com/rivetron/vowtro/internal/web"
)

// version is set at build time.
var version = "dev"

const usage = `Usage: vowtro [command]

  all                     run the web app and the worker together (default)
  serve                   run only the web app and API
  worker                  run only the background worker
  migrate                 update the database and exit
  reset-password <email>  print a new password for someone who cannot sign in
  change-key              encrypt everything again, from VOWTRO_OLD_SECRET_KEY to VOWTRO_SECRET_KEY
  backup                  make a backup every day and keep the journal up to date
  backup-now              make one backup and exit
  apply-journal <file>    after a restore, bring back later deletions and withdrawals; - reads standard input
  healthcheck             exit 0 when the local server is ready
  notices                 print the licences of the open source software inside
  version                 print the version
`

// vow is not in the usage text. Finding it is the point.
const vow = `
  \\      //   VTO-02
   \\    //    Vowtro, by Rivetron
    \\  //
     \\ o      I will stop when asked.
      \\       I will delete only what a person approves.
       o       I will check again, because data has a way of coming home.
               I will write it all down.

`

func main() {
	command := "all"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, command, os.Args[min(2, len(os.Args)):]); err != nil {
		fmt.Fprintln(os.Stderr, "vowtro:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, command string, args []string) error {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	switch command {
	case "version":
		fmt.Println("VTO-02 Vowtro", version, core.Edition, "edition")
		return nil
	case "help", "-h", "--help":
		fmt.Print(usage)
		return nil
	case "vow":
		fmt.Print(vow)
		return nil
	case "notices":
		b, err := fs.ReadFile(web.Files(), "notices.txt")
		if err != nil {
			return errors.New("only a build from the Dockerfile holds the notices")
		}
		_, err = os.Stdout.Write(b)
		return err
	case "healthcheck":
		return healthcheck(ctx)
	case "all", "serve", "worker", "migrate", "reset-password", "change-key", "backup", "backup-now", "apply-journal":
	default:
		return fmt.Errorf("unknown command %q\n\n%s", command, usage)
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("settings:\n%w", err)
	}
	demo := useLicences(&cfg)
	base, err := url.Parse(cfg.BaseURL)
	if err != nil {
		return fmt.Errorf("VOWTRO_BASE_URL: %w", err)
	}
	if local := base.Hostname() == "localhost" || net.ParseIP(base.Hostname()).IsLoopback(); !local {
		if demo {
			return errors.New("this is the demo build: anyone can make licences and sign in to it, so it only runs on localhost")
		}
		if !cfg.SecureCookies {
			log.Warn("VOWTRO_BASE_URL does not start with https, so passwords and sign-in cookies travel unprotected")
		}
	}
	if command == "migrate" {
		return migrate(ctx, cfg)
	}
	switch command {
	case "backup", "backup-now":
		return makeBackups(ctx, cfg, command == "backup", log)
	case "apply-journal":
		if len(args) != 1 {
			return errors.New("give the journal file, or - to read it from standard input")
		}
		return applyJournal(ctx, cfg, args[0])
	}
	db, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	if cfg.AutoMigrate {
		if err := store.Migrate(ctx, db); err != nil {
			return fmt.Errorf("updating the database, which vowtro migrate does when this login may not: %w", err)
		}
	}
	if owns, err := store.Owns(ctx, db); err != nil {
		return err
	} else if owns {
		log.Warn("the app signs in to Postgres as the owner of its tables; docs/self-hosting.md shows how to give it a smaller login")
	}
	if command == "change-key" {
		return changeKey(ctx, db, cfg)
	}
	sink, err := analytics.Open(ctx, cfg)
	if err != nil {
		return err
	}
	keys, err := core.OpenKeys(ctx, db, cfg.SecretKey)
	if err != nil {
		return err
	}
	c := core.New(db, cfg, keys, sink, log)

	if command == "reset-password" {
		if len(args) != 1 {
			return errors.New("give the person's email address")
		}
		password, err := c.ResetPassword(ctx, args[0])
		if err != nil {
			return err
		}
		fmt.Println("New password:", password)
		return nil
	}

	group, ctx := errgroup.WithContext(ctx)
	count := func(h http.Handler) http.Handler { return h }
	if cfg.MetricsAddr != "" {
		m := metrics.New(c, version)
		count = m.Count
		group.Go(func() error { return serve(ctx, cfg.MetricsAddr, m.Handler(), log) })
	}
	if command != "serve" {
		group.Go(func() error { return c.Work(ctx) })
	}
	if command != "worker" {
		needsSetup, err := c.NeedsSetup(ctx)
		if err != nil {
			return err
		}
		if needsSetup {
			log.Info("open the app and enter this setup code", "url", cfg.BaseURL, "setup_code", c.SetupToken())
		}
		group.Go(func() error { return serve(ctx, cfg.Addr, count(api.New(c, cfg, web.Files(), version, log)), log) })
	}
	return group.Wait()
}

// asOwner opens the database with the owner's login, for work that the app itself may not do.
func asOwner(ctx context.Context, cfg config.Config, log *slog.Logger) (*pgxpool.Pool, *core.Core, error) {
	db, err := store.Open(ctx, cmp.Or(cfg.OwnerDatabaseURL, cfg.DatabaseURL))
	if err != nil {
		return nil, nil, err
	}
	keys, err := core.OpenKeys(ctx, db, cfg.SecretKey)
	if err != nil {
		db.Close()
		return nil, nil, err
	}
	return db, core.New(db, cfg, keys, nil, log), nil
}

func makeBackups(ctx context.Context, cfg config.Config, always bool, log *slog.Logger) error {
	set, err := config.LoadBackup()
	if err != nil {
		return fmt.Errorf("settings:\n%w", err)
	}
	db, c, err := asOwner(ctx, cfg, log)
	if err != nil {
		return err
	}
	defer db.Close()
	r, err := backup.New(c, db, cmp.Or(cfg.OwnerDatabaseURL, cfg.DatabaseURL), cfg, set, log)
	if err != nil {
		return err
	}
	if always {
		return r.Run(ctx)
	}
	b := r.Make(ctx)
	if b.Error != "" {
		return errors.New(b.Error)
	}
	tried := "not tried out"
	if b.Tried != nil {
		tried = fmt.Sprintf("restored as a trial with %d evidence entries", *b.Tried)
	}
	fmt.Printf("Backup made: %d bytes, %s.\n", b.Bytes, tried)
	return r.Journal(ctx)
}

func applyJournal(ctx context.Context, cfg config.Config, file string) error {
	var sealed []byte
	var err error
	if file == "-" {
		sealed, err = io.ReadAll(os.Stdin)
	} else {
		sealed, err = os.ReadFile(file)
	}
	if err != nil {
		return err
	}
	// The backup can come from an older version than the journal.
	if err := migrate(ctx, cfg); err != nil {
		return err
	}
	db, c, err := asOwner(ctx, cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		return err
	}
	defer db.Close()
	j, err := c.OpenJournal(sealed)
	if err != nil {
		return err
	}
	done, err := c.ApplyJournal(ctx, j)
	if err != nil {
		return err
	}
	fmt.Print(done.Say())
	return nil
}

func changeKey(ctx context.Context, db *pgxpool.Pool, cfg config.Config) error {
	if cfg.OldSecretKey == nil {
		return errors.New("set VOWTRO_SECRET_KEY to the new key and VOWTRO_OLD_SECRET_KEY to the one in use until now")
	}
	if bytes.Equal(cfg.OldSecretKey, cfg.SecretKey) {
		return errors.New("the new key is the same as the old one")
	}
	// A Vowtro that still runs would go on writing with the old key.
	if n, err := store.Others(ctx, db); err != nil {
		return err
	} else if n > 0 {
		return fmt.Errorf("something else is connected to the database (%d connections); stop Vowtro and any other program first", n)
	}
	if err := core.ChangeKey(ctx, db, cfg.OldSecretKey, cfg.SecretKey); err != nil {
		return fmt.Errorf("the key was not changed: %w", err)
	}
	fmt.Println("The key was changed. Everyone has to sign in again, and links in emails that were already sent have ended.")
	fmt.Println("Keep the old key for as long as you keep backups from before now.")
	return nil
}

// migrate uses the owner's login when there is one, and then limits what the app's own login may do.
func migrate(ctx context.Context, cfg config.Config) error {
	owner := cmp.Or(cfg.OwnerDatabaseURL, cfg.DatabaseURL)
	db, err := store.Open(ctx, owner)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := store.Migrate(ctx, db); err != nil {
		return fmt.Errorf("updating the database: %w", err)
	}
	if owner == cfg.DatabaseURL {
		return nil
	}
	if err := store.AllowApp(ctx, db, cfg.DatabaseURL); err != nil {
		return fmt.Errorf("setting up the app's login: %w", err)
	}
	return nil
}

func serve(ctx context.Context, addr string, handler http.Handler, log *slog.Logger) error {
	server := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 2 * time.Minute, IdleTimeout: 2 * time.Minute}
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	log.Info("listening", "addr", addr, "version", version)
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return server.Shutdown(stopCtx)
}

func healthcheck(ctx context.Context) error {
	addr := os.Getenv("VOWTRO_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+port+"/readyz", nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("not ready: status %d", res.StatusCode)
	}
	return nil
}
