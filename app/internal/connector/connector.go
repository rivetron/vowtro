// Package connector lets Vowtro act on one System. To support a new kind of system, implement
// Connector and add a line to kinds.
package connector

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/rivetron/vowtro/internal/crypt"
)

// Subject is the person a request is about. At least one identifier is set.
type Subject struct {
	Email      string `json:"email,omitempty"`
	Phone      string `json:"phone,omitempty"`
	ExternalID string `json:"external_id,omitempty"`
}

func (s Subject) Normalize() Subject {
	phone := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' || r == '+' {
			return r
		}
		return -1
	}, s.Phone)
	return Subject{
		Email:      strings.ToLower(strings.TrimSpace(s.Email)),
		Phone:      phone,
		ExternalID: strings.TrimSpace(s.ExternalID),
	}
}

func (s Subject) Get(identity string) string {
	switch identity {
	case "phone":
		return s.Phone
	case "external_id":
		return s.ExternalID
	}
	return s.Email
}

func SubjectFrom(identity, value string) Subject {
	switch identity {
	case "phone":
		return Subject{Phone: value}.Normalize()
	case "external_id":
		return Subject{ExternalID: value}.Normalize()
	}
	return Subject{Email: value}.Normalize()
}

// Call identifies one action. ID stays the same across retries so the target can ignore repeats.
type Call struct {
	ID       string
	Subject  Subject
	Purposes []string
	// Approved is what a person saw before they approved a deletion. Without it, nothing is compared.
	Approved []Part
}

type Connector interface {
	// Test confirms the system is reachable and set up correctly. It changes nothing.
	Test(ctx context.Context) error
	// Find counts the records held about a person.
	Find(ctx context.Context, c Call) (int, error)
	// Stop ends the use of the person's data for the given purposes.
	Stop(ctx context.Context, c Call) error
	// Start allows the use again, after the person agreed. It may only be called with their consent.
	Start(ctx context.Context, c Call) error
	// InUse counts the person's records still used for the given purposes. A system that cannot say
	// answers ErrUnsupported, never zero.
	InUse(ctx context.Context, c Call) (int, error)
	// Delete removes the person and returns how many records changed. Repeating it is safe.
	Delete(ctx context.Context, c Call) (int, error)
}

// Matcher finds deleted people who are back, given only keyed hashes of their identifier.
type Matcher interface {
	Match(ctx context.Context, key []byte, hashes [][]byte) ([]Subject, error)
}

// Identifier knows the company's own ID for a person. Other databases often hold nothing else about who
// a row belongs to.
type Identifier interface {
	OwnIDs(ctx context.Context, c Call) ([]string, error)
}

// Describer lists the fields a system has, without reading any records.
type Describer interface {
	Fields(ctx context.Context) ([]Field, error)
}

// Adviser says what would make a system faster to search, as statements its owner can run.
type Adviser interface {
	Advice(ctx context.Context) ([]string, error)
}

// Cautioner warns about what a database does by itself when Vowtro deletes there, such as rows it takes along.
type Cautioner interface {
	Cautions(ctx context.Context) ([]string, error)
}

// Reader copies what a system holds about a person, so that they can see it.
type Reader interface {
	Read(ctx context.Context, c Call) ([]Records, error)
}

type Field struct {
	Name string
	// Link is the column in the same table that leads to the person, if the system says so. To is what it points at,
	// such as orders.id, unless that is the person.
	Link, To string
}

var (
	// ErrPending means the target accepted the work but has not finished. Try again later.
	ErrPending = errors.New("the system is still working on it")
	// ErrUnsupported means the system cannot do this, so a person has to.
	ErrUnsupported = errors.New("not supported by this system")
	// ErrUnknown means the system has no record of the person whose use should start.
	ErrUnknown = errors.New("this system does not know the person")
)

type Options struct {
	Identity             string
	AllowPrivateNetworks bool
	// Bridge is where databases that only have a Java driver are reached. It is empty when there is none.
	Bridge Bridge
	// LookOnly means that people delete here themselves, so the login does not need the right to change anything.
	LookOnly bool
	// SecretsDir holds the files that $(name) stands for.
	SecretsDir string
}

// Bridge is the address and the key of the JDBC bridge that runs next to Vowtro.
type Bridge struct{ URL, Token string }

// MatchHash is what a customer's own webhook code computes to compare identifiers.
func MatchHash(key []byte, identity, value string) []byte {
	return crypt.HMAC(key, SubjectFrom(identity, value).Get(identity))
}

func contains(hashes [][]byte, h []byte) bool {
	for _, x := range hashes {
		if hmac.Equal(x, h) {
			return true
		}
	}
	return false
}

func decode(config json.RawMessage, into any) error {
	d := json.NewDecoder(strings.NewReader(string(config)))
	d.DisallowUnknownFields()
	if err := d.Decode(into); err != nil {
		return fmt.Errorf("connection settings: %w", err)
	}
	return nil
}
