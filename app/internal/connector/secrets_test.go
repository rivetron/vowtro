package connector

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSecretsComeFromFiles(t *testing.T) {
	dir := t.TempDir()
	for name, value := range map[string]string{"shop.password": "p@ss/w rd+%\n", "token": "abc", "empty": "\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	outside := filepath.Join(filepath.Dir(dir), "outside")
	if err := os.WriteFile(outside, []byte("no"), 0o600); err != nil {
		t.Fatal(err)
	}
	o := Options{SecretsDir: dir}
	got, err := o.fillConfig([]byte(`{"dsn":"postgres://a:$(shop.password)@h/db","secret":"$(token)","headers":{"Authorization":"Bearer $(token)"},"table":"$(token)"}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`postgres://a:p%40ss%2Fw%20rd%2B%25@h/db`, `"secret":"abc"`, `"Bearer abc"`, `"table":"$(token)"`} {
		if !strings.Contains(string(got), want) {
			t.Errorf("%s is missing in %s", want, got)
		}
	}
	for config, problem := range map[string]string{
		`{"dsn":"postgres://$(none)@h/db"}`: "no secret called none", `{"secret":"$(empty)"}`: "is empty",
	} {
		if _, err := o.fillConfig([]byte(config)); err == nil || !strings.Contains(err.Error(), problem) {
			t.Errorf("%s: %v", config, err)
		}
	}
	// A name cannot leave the folder, so this is only text.
	if got, err := o.fillConfig([]byte(`{"secret":"$(../outside)"}`)); err != nil || strings.Contains(string(got), `"no"`) {
		t.Errorf("%s: %v", got, err)
	}
	if _, err := (Options{}).fillConfig([]byte(`{"secret":"$(token)"}`)); err == nil || !strings.Contains(err.Error(), "VOWTRO_SECRETS_DIR") {
		t.Errorf("without a folder: %v", err)
	}
}
