package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const key = "a2tra2tra2tra2tra2tra2tra2tra2tra2tra2tra2s="

func TestLoad(t *testing.T) {
	file := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(file, []byte(key+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VOWTRO_SECRET_KEY_FILE", file)
	t.Setenv("VOWTRO_DATABASE_URL", "postgres://db/vowtro")
	t.Setenv("VOWTRO_BASE_URL", "https://privacy.example.com/")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(c.SecretKey) != 32 || !c.SecureCookies || len(c.RecheckDelays) != 3 || c.BaseURL != "https://privacy.example.com" {
		t.Fatalf("%+v", c)
	}
}

func TestLoadListsEveryProblem(t *testing.T) {
	t.Setenv("VOWTRO_SECRET_KEY", "short")
	t.Setenv("VOWTRO_WORKERS", "0")
	t.Setenv("VOWTRO_RECHECK_DELAYS", "24h,soon")
	t.Setenv("VOWTRO_ANALYTICS_SINK", "bigquery")
	_, err := Load()
	if err == nil {
		t.Fatal("accepted")
	}
	for _, name := range []string{"DATABASE_URL", "SECRET_KEY", "WORKERS", "RECHECK_DELAYS", "BIGQUERY_PROJECT"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("%s is not mentioned in: %v", name, err)
		}
	}
}
