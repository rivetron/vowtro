package backup

import (
	"bytes"
	"crypto/rand"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// Files have to open with openssl alone, and the other way round, because backup.sh and restore.sh use it.
func TestSealIsWhatOpensslMakes(t *testing.T) {
	tool, err := exec.LookPath("openssl")
	if err != nil {
		t.Skip("openssl is not installed")
	}
	const key = "a+key/that=is long enough"
	openssl := func(t *testing.T, in []byte, args ...string) []byte {
		t.Helper()
		cmd := exec.Command(tool, append([]string{"enc", "-aes-256-cbc", "-pbkdf2", "-iter", "600000", "-pass", "env:KEY"}, args...)...)
		cmd.Env, cmd.Stdin = []string{"KEY=" + key}, bytes.NewReader(in)
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	for _, size := range []int{0, 15, 16, 64<<10 + 1} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			t.Parallel()
			plain := make([]byte, size)
			rand.Read(plain)
			var sealed bytes.Buffer
			s, err := seal(&sealed, key)
			if err != nil {
				t.Fatal(err)
			}
			for rest := plain; len(rest) > 0; {
				n := min(len(rest), 7001)
				if _, err := s.Write(rest[:n]); err != nil {
					t.Fatal(err)
				}
				rest = rest[n:]
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			if got := openssl(t, sealed.Bytes(), "-d"); !bytes.Equal(got, plain) {
				t.Errorf("%d bytes: openssl reads something else", size)
			}
			var back bytes.Buffer
			if err := unseal(&back, bytes.NewReader(openssl(t, plain, "-salt")), key); err != nil || !bytes.Equal(back.Bytes(), plain) {
				t.Errorf("%d bytes from openssl: %v", size, err)
			}
			for name, bad := range map[string][]byte{"cut short": sealed.Bytes()[:sealed.Len()-5], "empty": nil, "no salt": []byte(strings.Repeat("x", 48))} {
				if err := unseal(&bytes.Buffer{}, bytes.NewReader(bad), key); err == nil {
					t.Errorf("%d bytes, %s: opened", size, name)
				}
			}
		})
	}
}
