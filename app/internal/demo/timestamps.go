package demo

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"time"

	"github.com/digitorus/timestamp"
)

// TimeService is a pretend timestamp authority, with a certificate that nobody outside knows. The last three fields let
// tests make it lie or stop.
type TimeService struct {
	// Root is the certificate to check its answers with.
	Root  []byte
	Late  time.Duration
	Other bool
	Off   bool

	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

func NewTimeService() (*TimeService, error) {
	now := time.Now()
	root := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Demo time authority"}, NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(10, 0, 0),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	cert := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "Demo time service"}, NotBefore: root.NotBefore, NotAfter: root.NotAfter, KeyUsage: x509.KeyUsageDigitalSignature,
		// Its only use is timestamps, and programs may not ignore that. The standard asks for both.
		ExtraExtensions: []pkix.Extension{{Id: []int{2, 5, 29, 37}, Critical: true, Value: []byte{0x30, 0x0a, 0x06, 0x08, 0x2b, 0x06, 0x01, 0x05, 0x05, 0x07, 0x03, 0x08}}}}
	rootKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	s := &TimeService{}
	if s.key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader); err != nil {
		return nil, err
	}
	raw, err := x509.CreateCertificate(rand.Reader, root, root, &rootKey.PublicKey, rootKey)
	if err != nil {
		return nil, err
	}
	s.Root = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: raw})
	if raw, err = x509.CreateCertificate(rand.Reader, cert, root, &s.key.PublicKey, rootKey); err != nil {
		return nil, err
	}
	s.cert, err = x509.ParseCertificate(raw)
	return s, err
}

func (s *TimeService) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(http.MaxBytesReader(w, r.Body, 10<<10))
	q, err := timestamp.ParseRequest(body)
	if err != nil || s.Off {
		http.Error(w, "send a timestamp request", http.StatusServiceUnavailable)
		return
	}
	hashed := q.HashedMessage
	if s.Other {
		hashed = bytes.Repeat([]byte{1}, len(hashed))
	}
	out, err := (&timestamp.Timestamp{HashAlgorithm: q.HashAlgorithm, HashedMessage: hashed, Time: time.Now().Add(s.Late), Nonce: q.Nonce,
		Policy: []int{1, 2, 3, 4}, AddTSACertificate: q.Certificates}).CreateResponse(s.cert, s.key)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/timestamp-reply")
	w.Write(out)
}
