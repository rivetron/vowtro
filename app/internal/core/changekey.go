package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rivetron/vowtro/internal/crypt"
	"github.com/rivetron/vowtro/internal/store"
)

const (
	keySetting = "key"
	keptLabel  = "kept-keys"
)

type keySettings struct {
	// Kept is what is still needed of older secret keys. It also shows whether a key belongs to this database.
	Kept []byte `json:"kept"`
}

var errWrongKey = errors.New("VOWTRO_SECRET_KEY is not the key this database was set up with. Nothing was changed")

// OpenKeys makes the keys for this database, and refuses a secret that belongs to another one. Without this, a wrong
// secret would only show later, as connections and requests that cannot be read.
func OpenKeys(ctx context.Context, db store.DB, secret []byte) (*crypt.Keys, error) {
	keys, err := crypt.New(secret)
	if err != nil {
		return nil, err
	}
	s, err := readSetting(ctx, db, keySetting, keySettings{})
	if err != nil {
		return nil, err
	}
	if s.Kept == nil {
		// The first start, or the first one with a version that checks this.
		var sealed []byte
		err := db.QueryRow(ctx, `select match_key_enc from systems order by created_at limit 1`).Scan(&sealed)
		if err == nil {
			_, err = keys.Open("match-key", sealed)
			if err != nil {
				return nil, errWrongKey
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		b, err := json.Marshal(keySettings{keys.Seal(keptLabel, []byte("{}"))})
		if err != nil {
			return nil, err
		}
		if _, err := db.Exec(ctx, `insert into settings (key, value) values ($1, $2) on conflict (key) do nothing`, keySetting, b); err != nil {
			return nil, err
		}
		if s, err = readSetting(ctx, db, keySetting, s); err != nil {
			return nil, err
		}
	}
	b, err := keys.Open(keptLabel, s.Kept)
	if err != nil {
		return nil, errWrongKey
	}
	var kept crypt.Kept
	if err := json.Unmarshal(b, &kept); err != nil {
		return nil, err
	}
	keys.Use(kept)
	return keys, nil
}

// sealedColumns is everything that is stored encrypted. A test compares it with the tables. {id} in a label is the row's own ID.
var sealedColumns = []struct{ table, id, column, label string }{
	{"systems", "id", "config_enc", "system-config"},
	{"systems", "id", "match_key_enc", "match-key"},
	{"event_endpoints", "id", "secret_enc", "endpoint"},
	{"users", "id", "totp_enc", "totp:{id}"},
	{"requests", "id", "subject_enc", "subject"},
	{"requests", "id", "message_enc", "message"},
	{"requests", "id", "answer_enc", "answer"},
	{"tasks", "id", "copy_enc", copyLabel},
	{"person_files", "request_id", "file_enc", fileLabel},
	{"asks", "id", "subject_enc", "subject"},
	{"whatsapp_messages", "id", "sealed", "whatsapp-message"},
}

// sealedJSON is what is stored encrypted inside a JSON value.
var sealedJSON = []struct{ table, id, column, where, field, label string }{
	{"settings", "key", "value", "key = 'sso'", "secret_enc", "sso"},
	{"settings", "key", "value", "key = 'whatsapp'", "secret", "whatsapp"},
	{"jobs", "id", "payload", "status = 'queued' and kind = 'mail'", "sealed", jobMail},
	{"jobs", "id", "payload", "status = 'queued' and kind = 'start'", "subject", "subject"},
}

// ChangeKey encrypts everything again under a new secret, or changes nothing. No other Vowtro may be running.
//
// The evidence keeps its old hashes, because writing them again is what they are there to prevent. New entries use the
// new key. The hashes that recognise a person stay as they are too: who they stand for is no longer stored. So does the
// installation code, or the licence would stop working.
func ChangeKey(ctx context.Context, db *pgxpool.Pool, from, to []byte) error {
	old, err := OpenKeys(ctx, db, from)
	if err != nil {
		return err
	}
	next, err := crypt.New(to)
	if err != nil {
		return err
	}
	again := func(label string, sealed []byte) ([]byte, error) {
		plain, err := old.Open(label, sealed)
		if err != nil {
			return nil, err
		}
		return next.Seal(label, plain), nil
	}
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(7361002)`); err != nil {
			return err
		}
		var last int64
		if err := tx.QueryRow(ctx, `select coalesce(max(seq), 0) from evidence`).Scan(&last); err != nil {
			return err
		}
		if err := knowsEverySeal(ctx, tx); err != nil {
			return err
		}
		kept := old.Keep(last)
		next.Use(kept)
		for _, s := range sealedColumns {
			err := eachRow(ctx, tx, s.table, s.id, s.column+" is not null", func(id string) error {
				var sealed []byte
				if err := tx.QueryRow(ctx, fmt.Sprintf(`select %s from %s where %s::text = $1`, s.column, s.table, s.id), id).Scan(&sealed); err != nil {
					return err
				}
				sealed, err := again(strings.ReplaceAll(s.label, "{id}", id), sealed)
				if err != nil {
					return fmt.Errorf("%s.%s of %s: %w", s.table, s.column, id, err)
				}
				_, err = tx.Exec(ctx, fmt.Sprintf(`update %s set %s = $2 where %s::text = $1`, s.table, s.column, s.id), id, sealed)
				return err
			})
			if err != nil {
				return err
			}
		}
		for _, s := range sealedJSON {
			err := eachRow(ctx, tx, s.table, s.id, s.where, func(id string) error {
				var sealed []byte
				if err := tx.QueryRow(ctx, fmt.Sprintf(`select decode(%s->>'%s', 'base64') from %s where %s::text = $1`, s.column, s.field, s.table, s.id), id).Scan(&sealed); err != nil || sealed == nil {
					return err
				}
				sealed, err := again(s.label, sealed)
				if err != nil {
					return fmt.Errorf("%s %s: %w", s.table, id, err)
				}
				value, err := json.Marshal(sealed)
				if err != nil {
					return err
				}
				_, err = tx.Exec(ctx, fmt.Sprintf(`update %s set %s = jsonb_set(%s, '{%s}', $2) where %s::text = $1`, s.table, s.column, s.column, s.field, s.id), id, value)
				return err
			})
			if err != nil {
				return err
			}
		}
		// Whoever had the old key may also have been signed in.
		if _, err := tx.Exec(ctx, `delete from sessions`); err != nil {
			return err
		}
		b, err := json.Marshal(kept)
		if err != nil {
			return err
		}
		if err := putSetting(ctx, tx, keySetting, keySettings{next.Seal(keptLabel, b)}); err != nil {
			return err
		}
		return (&Core{db: db, keys: next}).record(ctx, tx, System, "", "key.changed", "The secret key was changed, and everyone was signed out", nil)
	})
}

// knowsEverySeal finds an encrypted column that was added without a line in sealedColumns. Its content would be lost.
func knowsEverySeal(ctx context.Context, tx pgx.Tx) error {
	// Sessions are deleted, so what they hold does not matter. Wording is the hash of a text, and an outside timestamp is
	// for anyone to read.
	rows, err := tx.Query(ctx, `select table_name || '.' || column_name from information_schema.columns where table_schema = current_schema()
		and data_type = 'bytea' and column_name not like '%hash' and table_name <> 'sessions' and column_name <> 'wording'
		and table_name <> 'evidence_stamps'`)
	if err != nil {
		return err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, s := range sealedColumns {
		names = slices.DeleteFunc(names, func(n string) bool { return n == s.table+"."+s.column })
	}
	if len(names) > 0 {
		return fmt.Errorf("this version does not know how to encrypt %s again", strings.Join(names, ", "))
	}
	return nil
}

func eachRow(ctx context.Context, tx pgx.Tx, table, id, where string, do func(id string) error) error {
	rows, err := tx.Query(ctx, fmt.Sprintf(`select %s::text from %s where %s`, id, table, where))
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := do(id); err != nil {
			return err
		}
	}
	return nil
}
