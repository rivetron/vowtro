package core

import "testing"

// The examples from RFC 6238, cut to six digits, so that every authenticator app agrees with Vowtro.
func TestCodesMatchTheStandard(t *testing.T) {
	secret := []byte("12345678901234567890")
	for at, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 20000000000: "353130"} {
		if got := TOTP(secret, at/codeLife); got != want {
			t.Errorf("at %d: %s, want %s", at, got, want)
		}
	}
}
