// Package backup makes a backup of Vowtro's own database every day, proves that it can be restored, and keeps a journal
// of what a restore would forget. It runs in a container of its own, because it needs Postgres's programs, the login of
// the owner, and the secret key.
package backup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/errgroup"

	"github.com/rivetron/vowtro/internal/config"
	"github.com/rivetron/vowtro/internal/connector"
	"github.com/rivetron/vowtro/internal/core"
	"github.com/rivetron/vowtro/internal/store"
)

const (
	// Files from backup.sh have another name, so nothing here ever removes one of those.
	prefix, suffix = "vowtro-daily-", ".dump.enc"
	// JournalFile is always the newest journal. A bucket that keeps old versions keeps the earlier ones too.
	JournalFile = "vowtro.journal"
	// longest is how long one backup may take, with everything that belongs to it.
	longest = 6 * time.Hour
	// largest is what S3 storage takes in one piece.
	largest = 5 << 30
	// fewest files stay, however old they are.
	fewest = 3
)

type Runner struct {
	core *core.Core
	db   *pgxpool.Pool
	// url is the owner's login, and secret the key that the evidence is checked with.
	url    string
	secret []byte
	set    config.Backup
	cfg    config.Config
	log    *slog.Logger
	http   *http.Client
	// sent is the end of the journal that the bucket has. It is empty after a start, so the first one always goes.
	sent string
}

// storage has no limit on the whole call, because a large file takes its time.
var storage = &http.Client{
	Transport:     &http.Transport{Proxy: http.ProxyFromEnvironment, TLSHandshakeTimeout: 15 * time.Second, ResponseHeaderTimeout: 5 * time.Minute},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// New needs the owner's login, because the app's own cannot read everything that a restore needs.
func New(c *core.Core, db *pgxpool.Pool, ownerURL string, cfg config.Config, set config.Backup, log *slog.Logger) (*Runner, error) {
	if set.URL != "" {
		if err := connector.CheckURL(set.URL); err != nil {
			return nil, fmt.Errorf("VOWTRO_BACKUP_S3_URL: %w", err)
		}
	}
	if err := os.MkdirAll(set.Folder, 0o700); err != nil {
		return nil, fmt.Errorf("the folder for backups: %w", err)
	}
	return &Runner{core: c, db: db, url: ownerURL, secret: cfg.SecretKey, set: set, cfg: cfg, log: log, http: storage}, nil
}

// Run makes one backup a day, and one at once if the last good one is more than a day old.
func (r *Runner) Run(ctx context.Context) error {
	group, ctx := errgroup.WithContext(ctx)
	group.Go(func() error {
		return repeat(ctx, r.set.JournalEvery, func() {
			if err := r.Journal(ctx); err != nil && ctx.Err() == nil {
				r.log.Error("the journal was not written", "error", err)
			}
		})
	})
	group.Go(func() error {
		for {
			wait := r.next(ctx, time.Now().UTC())
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(wait):
			}
			b := r.Make(ctx)
			if ctx.Err() != nil {
				return nil
			}
			if b.Error != "" {
				r.log.Error("the backup failed", "error", b.Error)
				// The next one may be a day away, which is long for a storage that was away for a minute.
				select {
				case <-ctx.Done():
					return nil
				case <-time.After(time.Hour):
				}
				continue
			}
			r.log.Info("backup made", "bytes", b.Bytes, "tried", b.Tried != nil, "away", b.Away)
		}
	})
	return group.Wait()
}

func repeat(ctx context.Context, every time.Duration, do func()) error {
	for {
		do()
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(every):
		}
	}
}

// next is how long to wait for the next backup.
func (r *Runner) next(ctx context.Context, now time.Time) time.Duration {
	last, err := r.core.LastBackup(ctx)
	if err != nil {
		return time.Minute
	}
	if last == nil || last.Success == nil || now.Sub(*last.Success) > 25*time.Hour || last.Error != "" {
		return 0
	}
	at := now.Truncate(24 * time.Hour).Add(r.set.At)
	if !at.After(now) {
		at = at.Add(24 * time.Hour)
	}
	return at.Sub(now)
}

// Make makes a backup, sends it away, tries it, and saves how that went.
func (r *Runner) Make(ctx context.Context) core.Backup {
	work, cancel := context.WithTimeout(ctx, longest)
	defer cancel()
	b := core.Backup{}
	err := r.make(work, &b)
	b.At = time.Now().UTC().Truncate(time.Second)
	if errors.Is(err, errBusy) {
		// The other one says how it went.
		return core.Backup{At: b.At, Error: err.Error()}
	}
	if err != nil {
		b.Error = err.Error()
	} else {
		b.Success = &b.At
	}
	if err := r.core.SaveBackup(context.WithoutCancel(ctx), b); err != nil && b.Error == "" {
		b.Error = "the result was not saved: " + err.Error()
	}
	return b
}

var errBusy = errors.New("another backup is running")

func (r *Runner) make(ctx context.Context, b *core.Backup) error {
	conn, err := r.db.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	var mine bool
	if err := conn.QueryRow(ctx, `select pg_try_advisory_lock(7361005)`).Scan(&mine); err != nil {
		return err
	}
	if !mine {
		return errBusy
	}
	defer conn.Exec(context.WithoutCancel(ctx), `select pg_advisory_unlock(7361005)`)

	var entries int64
	if err := conn.QueryRow(ctx, `select coalesce(max(seq), 0) from evidence`).Scan(&entries); err != nil {
		return err
	}
	path := filepath.Join(r.set.Folder, prefix+time.Now().UTC().Format("20060102T150405Z")+suffix)
	sum, size, err := r.dump(ctx, path)
	if err != nil {
		return fmt.Errorf("saving the database: %w", err)
	}
	b.Bytes = size
	if r.set.URL != "" {
		if err := r.send(ctx, path, sum, size); err != nil {
			return fmt.Errorf("sending the backup away: %w", err)
		}
		b.Away = true
	}
	if r.set.Try {
		found, err := r.try(ctx, path)
		if err != nil {
			return fmt.Errorf("trying out the backup: %w", err)
		}
		if found < entries {
			return fmt.Errorf("trying out the backup: it has %d of %d evidence entries", found, entries)
		}
		b.Tried = &found
	}
	return r.prune()
}

// program runs one of Postgres's programs. The password goes along in the environment, where a list of processes does
// not show it.
func program(ctx context.Context, name, dbURL string, args ...string) (*exec.Cmd, *bytes.Buffer, error) {
	u, err := url.Parse(dbURL)
	if err != nil {
		return nil, nil, errors.New("the database address is not valid")
	}
	password, _ := u.User.Password()
	if u.User != nil {
		u.User = url.User(u.User.Username())
	}
	// These settings are for Vowtro's own connections. Postgres's programs refuse what they do not know.
	q := u.Query()
	for key := range q {
		if strings.HasPrefix(key, "pool_") || key == "default_query_exec_mode" {
			q.Del(key)
		}
	}
	u.RawQuery = q.Encode()
	cmd := exec.CommandContext(ctx, name, append(args, "--no-password", "-d", u.String())...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "PGPASSWORD=" + password, "HOME=/nonexistent", "LC_ALL=C"}
	said := &bytes.Buffer{}
	cmd.Stderr = said
	return cmd, said, nil
}

func why(err error, said *bytes.Buffer) error {
	if text := strings.TrimSpace(said.String()); text != "" {
		text, _, _ = strings.Cut(text, "\n")
		return errors.New(text[:min(len(text), 300)])
	}
	return err
}

// dump encrypts while it reads, so the plain content never reaches a disk.
func (r *Runner) dump(ctx context.Context, path string) (sum string, size int64, err error) {
	part := path + ".part"
	f, err := os.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", 0, err
	}
	defer os.Remove(part)
	defer f.Close()
	hash := sha256.New()
	sealed, err := seal(io.MultiWriter(f, hash), r.set.Passphrase)
	if err != nil {
		return "", 0, err
	}
	cmd, said, err := program(ctx, "pg_dump", r.url, "-Fc")
	if err != nil {
		return "", 0, err
	}
	cmd.Stdout = sealed
	if err := cmd.Run(); err != nil {
		return "", 0, why(err, said)
	}
	if err := errors.Join(sealed.Close(), f.Sync()); err != nil {
		return "", 0, err
	}
	info, err := f.Stat()
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(hash.Sum(nil)), info.Size(), os.Rename(part, path)
}

// try restores a backup into an empty database beside the real one, and checks the evidence there.
func (r *Runner) try(ctx context.Context, path string) (int64, error) {
	// The name belongs to this installation, so what an interrupted try left behind can be removed.
	name := pgx.Identifier{"vowtro_trial_" + strings.ToLower(r.core.Install())}.Sanitize()
	drop := func() {
		if _, err := r.db.Exec(context.WithoutCancel(ctx), `drop database if exists `+name+` with (force)`); err != nil {
			r.log.Error("the database of a trial was not removed", "error", err)
		}
	}
	drop()
	if _, err := r.db.Exec(ctx, `create database `+name+` template template0`); err != nil {
		return 0, fmt.Errorf("this login may not create a database for it; VOWTRO_BACKUP_TRY=false leaves this out: %w", err)
	}
	defer drop()
	if _, err := r.db.Exec(ctx, `revoke all on database `+name+` from public`); err != nil {
		return 0, err
	}
	u, err := url.Parse(r.url)
	if err != nil {
		return 0, err
	}
	u.Path = "/vowtro_trial_" + strings.ToLower(r.core.Install())

	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	cmd, said, err := program(ctx, "pg_restore", u.String(), "--no-owner", "--no-privileges", "--exit-on-error")
	if err != nil {
		return 0, err
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		return 0, err
	}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	opened := unseal(in, f, r.set.Passphrase)
	in.Close()
	if err := cmd.Wait(); err != nil {
		return 0, why(err, said)
	}
	if opened != nil {
		return 0, opened
	}

	db, err := store.Open(ctx, u.String())
	if err != nil {
		return 0, err
	}
	defer db.Close()
	keys, err := core.OpenKeys(ctx, db, r.secret)
	if err != nil {
		return 0, err
	}
	v, err := core.New(db, r.cfg, keys, nil, r.log).VerifyEvidence(ctx)
	switch {
	case err != nil:
		return 0, err
	case v.BrokenAt > 0:
		return 0, fmt.Errorf("entry %d of the evidence does not match", v.BrokenAt)
	case !v.OK:
		return 0, errors.New(v.StampProblem)
	}
	return v.Entries, nil
}

// prune removes old files after a good backup. Only the folder is tidied: a bucket has rules of its own for that, and
// this container has no need to delete there.
func (r *Runner) prune() error {
	files, err := filepath.Glob(filepath.Join(r.set.Folder, prefix+"*"+suffix))
	if err != nil {
		return err
	}
	slices.Sort(files)
	for _, f := range files[:max(len(files)-fewest, 0)] {
		made, err := time.Parse("20060102T150405Z", strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), prefix), suffix))
		if err != nil || time.Since(made) < time.Duration(r.set.Keep)*24*time.Hour {
			continue
		}
		if err := os.Remove(f); err != nil {
			return err
		}
	}
	return nil
}

// Journal writes what a restore of the newest backups would forget, if anything happened.
func (r *Runner) Journal(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	path := filepath.Join(r.set.Folder, JournalFile)
	sealed, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	j, err := r.core.ReadJournal(ctx, time.Now().AddDate(0, 0, -r.set.Keep-1))
	if err != nil {
		return err
	}
	if sealed != nil {
		// After the secret key was changed, the old journal only goes with the old backups.
		if before, err := r.core.OpenJournal(sealed); err != nil {
			if err := os.Rename(path, fmt.Sprintf("%s.%s.old", path, time.Now().UTC().Format("20060102T150405Z"))); err != nil {
				return err
			}
		} else if before.Seq == j.Seq && before.Head == j.Head && (r.set.URL == "" || r.sent == j.Head) {
			return nil
		} else if ok, err := r.core.Follows(ctx, before); err != nil {
			return err
		} else if !ok {
			return r.behind(ctx, before)
		}
	}
	if sealed, err = r.core.SealJournal(j); err != nil {
		return err
	}
	if err := os.WriteFile(path+".part", sealed, 0o600); err != nil {
		return err
	}
	if err := os.Rename(path+".part", path); err != nil {
		return err
	}
	if r.set.URL == "" {
		return nil
	}
	sum := sha256.Sum256(sealed)
	if err := r.send(ctx, path, hex.EncodeToString(sum[:]), int64(len(sealed))); err != nil {
		return err
	}
	r.sent = j.Head
	return nil
}

// behind keeps a journal safe that the database does not know. Otherwise the first minutes after a restore would
// overwrite the only thing that can complete it.
func (r *Runner) behind(ctx context.Context, j core.Journal) error {
	b, err := r.core.LastBackup(ctx)
	if err != nil {
		return err
	}
	problem := "the database is older than the journal of " + j.At.Format("2 January 2006 15:04") + " UTC, so a backup was restored without it. Apply the journal, as docs/self-hosting.md shows"
	if b == nil {
		b = &core.Backup{}
	}
	if b.Error != problem {
		b.At, b.Error = time.Now().UTC().Truncate(time.Second), problem
		if err := r.core.SaveBackup(ctx, *b); err != nil {
			return err
		}
	}
	return errors.New(problem)
}

// send puts one file into the bucket.
func (r *Runner) send(ctx context.Context, path, sum string, size int64) error {
	if size > largest {
		return errors.New("it is larger than 5 GB, which this storage does not take in one piece; copy the folder with a program of your own and leave VOWTRO_BACKUP_S3_URL empty")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, r.set.URL+"/"+filepath.Base(path), f)
	if err != nil {
		return err
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("X-Amz-Content-Sha256", sum)
	if err := v4.NewSigner(func(o *v4.SignerOptions) { o.DisableURIPathEscaping = true }).SignHTTP(ctx,
		aws.Credentials{AccessKeyID: r.set.Key, SecretAccessKey: r.set.Secret}, req, sum, "s3", r.set.Region, time.Now()); err != nil {
		return err
	}
	res, err := r.http.Do(req)
	if err != nil {
		return errors.New("the storage does not answer")
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		said, _ := io.ReadAll(io.LimitReader(res.Body, 2000))
		return fmt.Errorf("the storage answered with status %d%s", res.StatusCode, codeOf(said))
	}
	return nil
}

// codeOf finds the short reason in an answer such as <Error><Code>AccessDenied</Code>.
func codeOf(body []byte) string {
	_, rest, ok := bytes.Cut(body, []byte("<Code>"))
	code, _, end := bytes.Cut(rest, []byte("</Code>"))
	if !ok || !end || len(code) > 60 {
		return ""
	}
	return ", " + string(code)
}
