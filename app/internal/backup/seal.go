package backup

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"io"
)

// The files open without Vowtro: openssl enc -d -aes-256-cbc -pbkdf2 -iter 600000 -pass env:KEY -in file
const (
	magic  = "Salted__"
	rounds = 600000
)

func cipherOf(passphrase string, salt []byte) (cipher.Block, []byte, error) {
	k, err := pbkdf2.Key(sha256.New, passphrase, salt, rounds, 32+aes.BlockSize)
	if err != nil {
		return nil, nil, err
	}
	block, err := aes.NewCipher(k[:32])
	return block, k[32:], err
}

// sealer encrypts what is written to it. Close adds the padding that marks the end.
type sealer struct {
	to   io.Writer
	mode cipher.BlockMode
	rest []byte
}

func seal(to io.Writer, passphrase string) (*sealer, error) {
	salt := make([]byte, 8)
	rand.Read(salt)
	block, iv, err := cipherOf(passphrase, salt)
	if err != nil {
		return nil, err
	}
	_, err = to.Write(append([]byte(magic), salt...))
	return &sealer{to: to, mode: cipher.NewCBCEncrypter(block, iv)}, err
}

func (s *sealer) Write(p []byte) (int, error) {
	s.rest = append(s.rest, p...)
	whole := len(s.rest) / aes.BlockSize * aes.BlockSize
	s.mode.CryptBlocks(s.rest[:whole], s.rest[:whole])
	if _, err := s.to.Write(s.rest[:whole]); err != nil {
		return 0, err
	}
	s.rest = append(s.rest[:0], s.rest[whole:]...)
	return len(p), nil
}

func (s *sealer) Close() error {
	n := aes.BlockSize - len(s.rest)
	for range n {
		s.rest = append(s.rest, byte(n))
	}
	s.mode.CryptBlocks(s.rest, s.rest)
	_, err := s.to.Write(s.rest)
	return err
}

var errDamaged = errors.New("it is damaged, or was made with another VOWTRO_SECRET_KEY")

// unseal copies the plain content of a sealed file to to.
func unseal(to io.Writer, from io.Reader, passphrase string) error {
	start := make([]byte, len(magic)+8)
	if _, err := io.ReadFull(from, start); err != nil || string(start[:len(magic)]) != magic {
		return errDamaged
	}
	block, iv, err := cipherOf(passphrase, start[len(magic):])
	if err != nil {
		return err
	}
	mode := cipher.NewCBCDecrypter(block, iv)
	// The last block is kept back, because only the end of the file tells which one has the padding.
	buf, last := make([]byte, 64<<10), []byte(nil)
	for {
		n, err := io.ReadFull(from, buf)
		if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
			return err
		}
		if n%aes.BlockSize != 0 {
			return errDamaged
		}
		if n > 0 {
			if _, err := to.Write(last); err != nil {
				return err
			}
			mode.CryptBlocks(buf[:n], buf[:n])
			if _, err := to.Write(buf[:n-aes.BlockSize]); err != nil {
				return err
			}
			last = append(last[:0], buf[n-aes.BlockSize:n]...)
		}
		if err != nil {
			break
		}
	}
	if last == nil {
		return errDamaged
	}
	pad := int(last[len(last)-1])
	if pad < 1 || pad > aes.BlockSize {
		return errDamaged
	}
	for _, b := range last[len(last)-pad:] {
		if int(b) != pad {
			return errDamaged
		}
	}
	_, err = to.Write(last[:len(last)-pad])
	return err
}
