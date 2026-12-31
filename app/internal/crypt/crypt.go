// Package crypt holds the instance's keys. Each use gets its own key derived from one secret.
package crypt

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"

	"golang.org/x/crypto/argon2"
)

type Keys struct {
	aead                     cipher.AEAD
	subject, evidence, setup []byte
	install                  string
	// old are the evidence keys of earlier secrets, oldest first.
	old []OldEvidence
}

// Kept is what an installation still needs of its earlier secrets.
type Kept struct {
	Subject  []byte        `json:"subject,omitempty"`
	Install  string        `json:"install,omitempty"`
	Evidence []OldEvidence `json:"evidence,omitempty"`
}

// OldEvidence is the key for the entries up to and including Until.
type OldEvidence struct {
	Until int64  `json:"until"`
	Key   []byte `json:"key"`
}

func New(secret []byte) (*Keys, error) {
	derive := func(use string) []byte {
		k, err := hkdf.Key(sha256.New, secret, nil, "vowtro/"+use, 32)
		if err != nil {
			panic(err)
		}
		return k
	}
	block, err := aes.NewCipher(derive("encrypt"))
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Keys{aead: aead, subject: derive("subject"), evidence: derive("evidence"), setup: derive("setup"),
		install: strings.ToUpper(hex.EncodeToString(derive("install")[:8]))}, nil
}

// Keep returns what the next secret has to take over. last is the newest evidence entry so far.
func (k *Keys) Keep(last int64) Kept {
	return Kept{Subject: k.subject, Install: k.install, Evidence: append(slices.Clone(k.old), OldEvidence{Until: last, Key: k.evidence})}
}

// Use takes over what earlier secrets left behind.
func (k *Keys) Use(kept Kept) {
	if kept.Subject != nil {
		k.subject = kept.Subject
	}
	if kept.Install != "" {
		k.install = kept.Install
	}
	k.old = kept.Evidence
}

// Seal encrypts plain. The label ties the result to one use, so it cannot be swapped into another column.
func (k *Keys) Seal(label string, plain []byte) []byte {
	nonce := make([]byte, k.aead.NonceSize())
	rand.Read(nonce)
	return k.aead.Seal(nonce, nonce, plain, []byte(label))
}

func (k *Keys) Open(label string, sealed []byte) ([]byte, error) {
	n := k.aead.NonceSize()
	if len(sealed) < n {
		return nil, errors.New("sealed value is too short")
	}
	return k.aead.Open(nil, sealed[:n], sealed[n:], []byte(label))
}

func (k *Keys) SubjectHash(value string) []byte { return HMAC(k.subject, value) }

// EvidenceHash covers one entry. Entries from before the secret changed need the key they were written with.
func (k *Keys) EvidenceHash(seq int64, value string) string {
	key := k.evidence
	for _, o := range k.old {
		if seq <= o.Until {
			key = o.Key
			break
		}
	}
	return hex.EncodeToString(HMAC(key, value))
}

// SetupToken is stable for an instance, so every replica logs and accepts the same one.
func (k *Keys) SetupToken() string { return hex.EncodeToString(HMAC(k.setup, "first-admin"))[:24] }

// Install names this installation in a licence. It comes from the secret key, so using one licence on two
// installations would mean sharing the key that opens both.
func (k *Keys) Install() string { return k.install }

func HMAC(key []byte, value string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(value))
	return m.Sum(nil)
}

func Hash(value string) []byte {
	h := sha256.Sum256([]byte(value))
	return h[:]
}

func Token(prefix string) string {
	b := make([]byte, 32)
	rand.Read(b)
	return prefix + base64.RawURLEncoding.EncodeToString(b)
}

func Equal(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

const (
	argonTime    = 2
	argonMemory  = 19 * 1024
	argonThreads = 1
)

// hashing keeps a flood of sign-ins from using up the server's memory, 19 MB at a time.
var hashing = make(chan struct{}, min(runtime.NumCPU(), 8))

func argon(password string, salt []byte, t, m uint32, p uint8, size uint32) []byte {
	hashing <- struct{}{}
	defer func() { <-hashing }()
	return argon2.IDKey([]byte(password), salt, t, m, p, size)
}

func HashPassword(password string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	key := argon(password, salt, argonTime, argonMemory, argonThreads, 32)
	enc := base64.RawStdEncoding.EncodeToString
	return fmt.Sprintf("argon2id$%d$%d$%d$%s$%s", argonTime, argonMemory, argonThreads, enc(salt), enc(key))
}

func CheckPassword(password, stored string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 6 || parts[0] != "argon2id" {
		return false
	}
	var t, m uint32
	var p uint8
	if _, err := fmt.Sscan(parts[1], &t); err != nil {
		return false
	}
	if _, err := fmt.Sscan(parts[2], &m); err != nil {
		return false
	}
	if _, err := fmt.Sscan(parts[3], &p); err != nil {
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil {
		return false
	}
	got := argon(password, salt, t, m, p, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}
