package core

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"time"

	"github.com/digitorus/timestamp"
	"github.com/jackc/pgx/v5"

	"github.com/rivetron/vowtro/internal/connector"
)

// Stamp is a signed statement by an outside service that an entry of the evidence existed at a time. Because each entry
// covers the ones before it, nobody can change or shorten the evidence up to there afterwards, not even whoever runs
// Vowtro.
type Stamp struct {
	Seq    int64     `json:"seq" db:"seq"`
	Hash   string    `json:"hash" db:"hash"`
	At     time.Time `json:"at" db:"at"`
	Signer string    `json:"signer" db:"signer"`
	// Trusted means that this server's list of authorities knows who stands behind the signer.
	Trusted bool `json:"trusted" db:"trusted"`
}

// StampService is where the time comes from. An empty address means that nothing is stamped.
type StampService struct {
	URL string `json:"url"`
	// Error says why the last try failed.
	Error string `json:"error"`
}

type Stamps struct {
	Service StampService `json:"service"`
	Stamps  []Stamp      `json:"stamps"`
}

const (
	stampKey     = "stamp_service"
	stampColumns = `seq, hash, at, signer, trusted`
)

func (c *Core) ListStamps(ctx context.Context) (out Stamps, err error) {
	if out.Service, err = getSetting(ctx, c, stampKey, StampService{}); err != nil {
		return out, err
	}
	out.Stamps, err = many[Stamp](ctx, c.db, `select `+stampColumns+` from evidence_stamps order by seq desc limit 100`)
	return out, err
}

// SetStampService checks a service by using it, and only then trusts the evidence to it.
func (c *Core) SetStampService(ctx context.Context, actor Actor, url string) error {
	url = strings.TrimSpace(url)
	what := "Outside timestamps switched off"
	if url != "" {
		// Most of these services only speak http. That is fine here: the answer is signed, and the question says nothing.
		if err := connector.CheckURL(url); err != nil {
			return invalid("the address %s", err)
		}
		if _, _, err := c.askTime(ctx, url, "a test"); err != nil {
			return invalid("this service gave no timestamp: %s", err)
		}
		what = "Outside timestamps switched on"
	}
	if err := c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		if err := putSetting(ctx, tx, stampKey, StampService{URL: url}); err != nil {
			return err
		}
		return c.record(ctx, tx, actor, "", "stamps.set", what, map[string]any{"service": url})
	}); err != nil || url == "" {
		return err
	}
	return c.StampNow(ctx)
}

// askTime sends the hash of a hash, which says nothing about anyone, and returns the signed answer.
func (c *Core) askTime(ctx context.Context, url, hash string) (*timestamp.Timestamp, Stamp, error) {
	s := Stamp{Hash: hash}
	nonce, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 64))
	if err != nil {
		return nil, s, err
	}
	question, err := timestamp.CreateRequest(strings.NewReader(hash), &timestamp.RequestOptions{Hash: crypto.SHA256, Certificates: true, Nonce: nonce})
	if err != nil {
		return nil, s, err
	}
	ctx, cancel := context.WithTimeout(ctx, checkTime)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(question))
	if err != nil {
		return nil, s, err
	}
	req.Header.Set("Content-Type", "application/timestamp-query")
	res, err := c.http.Do(req)
	if err != nil {
		return nil, s, errors.New("it does not answer")
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 256<<10))
	if err != nil || res.StatusCode != http.StatusOK {
		return nil, s, fmt.Errorf("it answered with status %d", res.StatusCode)
	}
	token, err := timestamp.ParseResponse(body)
	if err != nil {
		return nil, s, errors.New("its answer is not a valid timestamp")
	}
	switch {
	case token.Nonce == nil || token.Nonce.Cmp(nonce) != 0:
		return nil, s, errors.New("its answer belongs to another question")
	case time.Since(token.Time).Abs() > 10*time.Minute:
		return nil, s, errors.New("its clock and the clock of this server are more than ten minutes apart")
	}
	if err := covers(token, hash); err != nil {
		return nil, s, err
	}
	s.At = token.Time
	s.Signer, s.Trusted = signerOf(token)
	return token, s, nil
}

func covers(token *timestamp.Timestamp, hash string) error {
	if sum := sha256.Sum256([]byte(hash)); token.HashAlgorithm != crypto.SHA256 || !bytes.Equal(token.HashedMessage, sum[:]) {
		return errors.New("the timestamp is about something else")
	}
	if len(token.Certificates) == 0 {
		return errors.New("the timestamp does not say who signed it")
	}
	return nil
}

// signerOf names who signed, and whether this server knows an authority behind them.
func signerOf(token *timestamp.Timestamp) (string, bool) {
	between := x509.NewCertPool()
	for _, cert := range token.Certificates {
		between.AddCert(cert)
	}
	for _, cert := range token.Certificates {
		for _, use := range cert.ExtKeyUsage {
			if use == x509.ExtKeyUsageTimeStamping {
				_, err := cert.Verify(x509.VerifyOptions{Intermediates: between, CurrentTime: token.Time, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageTimeStamping}})
				return cert.Subject.CommonName, err == nil
			}
		}
	}
	return token.Certificates[0].Subject.CommonName, false
}

// StampNow gets a timestamp for the newest entry, unless it has one.
func (c *Core) StampNow(ctx context.Context) error {
	service, err := getSetting(ctx, c, stampKey, StampService{})
	if err != nil {
		return err
	}
	if service.URL == "" {
		return conflict("choose a timestamp service first")
	}
	var seq int64
	var hash string
	var done bool
	if err := c.db.QueryRow(ctx, `select seq, hash, exists (select from evidence_stamps s where s.seq = e.seq) from evidence e order by seq desc limit 1`).
		Scan(&seq, &hash, &done); err != nil || done {
		return err
	}
	token, s, err := c.askTime(ctx, service.URL, hash)
	if err != nil {
		if saved := c.stampFailed(ctx, service.URL, err.Error()); saved != nil {
			return saved
		}
		return &Error{Status: http.StatusBadGateway, Message: "no timestamp: " + err.Error()}
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `insert into evidence_stamps (seq, hash, at, signer, trusted, token) values ($1, $2, $3, $4, $5, $6) on conflict do nothing`,
			seq, hash, s.At, s.Signer, s.Trusted, token.RawToken)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		// Whoever listens keeps a copy that no one can reach from here.
		if err := c.emit(ctx, tx, "evidence.stamped", map[string]any{"seq": seq, "hash": hash, "stamped_at": s.At, "signer": s.Signer, "token": token.RawToken}); err != nil {
			return err
		}
		return stampState(ctx, tx, service.URL, "")
	})
}

func stampState(ctx context.Context, tx pgx.Tx, url, problem string) error {
	// Someone may have chosen another service in the meantime.
	_, err := tx.Exec(ctx, `update settings set value = jsonb_set(value, '{error}', to_jsonb($3::text)) where key = $1 and value->>'url' = $2`, stampKey, url, problem)
	return err
}

func (c *Core) stampFailed(ctx context.Context, url, problem string) error {
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error { return stampState(ctx, tx, url, problem) })
}

// stampDaily leaves a day out when nothing happened.
func (c *Core) stampDaily(ctx context.Context, _ json.RawMessage) error {
	service, err := getSetting(ctx, c, stampKey, StampService{})
	if err != nil || service.URL == "" {
		return err
	}
	return c.StampNow(ctx)
}

// StampToken is the signed answer itself, for anyone who wants to check it without Vowtro.
func (c *Core) StampToken(ctx context.Context, seq int64) ([]byte, error) {
	var token []byte
	err := c.db.QueryRow(ctx, `select token from evidence_stamps where seq = $1`, seq).Scan(&token)
	return token, known(err, "")
}

// checkStamps compares every timestamp with the entry it is about, and returns the newest entry that is covered.
func (c *Core) checkStamps(ctx context.Context) (covered int64, problem string, err error) {
	rows, err := c.db.Query(ctx, `select s.seq, s.hash, s.token, e.hash from evidence_stamps s left join evidence e on e.seq = s.seq order by s.seq`)
	if err != nil {
		return 0, "", err
	}
	defer rows.Close()
	for rows.Next() {
		var seq int64
		var hash string
		var raw []byte
		var now *string
		if err := rows.Scan(&seq, &hash, &raw, &now); err != nil {
			return 0, "", err
		}
		token, err := timestamp.Parse(raw)
		if err == nil {
			err = covers(token, hash)
		}
		switch {
		case err != nil:
			return covered, fmt.Sprintf("the timestamp of entry %d is damaged", seq), nil
		case now == nil:
			return covered, fmt.Sprintf("entry %d existed on %s and is gone now", seq, token.Time.UTC().Format("2 January 2006")), nil
		case *now != hash:
			return covered, fmt.Sprintf("entry %d is not the one that was there on %s", seq, token.Time.UTC().Format("2 January 2006")), nil
		}
		covered = seq
	}
	return covered, "", rows.Err()
}
