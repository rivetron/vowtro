// Package config reads every setting from environment variables, so the same image runs anywhere.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Addr string
	// MetricsAddr is a second address, for Prometheus only. It is off when empty, and never belongs on the internet.
	MetricsAddr string
	DatabaseURL string
	// OwnerDatabaseURL is a second login, for the migrate command only. Never give it to the app itself.
	OwnerDatabaseURL string
	SecretKey        []byte
	// OldSecretKey is the one before SecretKey, for the change-key command only.
	OldSecretKey  []byte
	BaseURL       string
	AutoMigrate   bool
	TrustProxy    bool
	SecureCookies bool
	// AllowPrivateNetworks lets connectors reach private addresses. Self-hosting usually needs it;
	// turn it off when one operator hosts instances for other companies.
	AllowPrivateNetworks bool
	// BridgeURL is the JDBC bridge, a second container for databases that only have a Java driver.
	BridgeURL, BridgeToken string
	// SecretsDir is a folder whose files stand in for $(name) in the settings of a system.
	SecretsDir string
	// EvidenceLog writes each entry of the evidence to the server's log as well.
	EvidenceLog bool
	// FrameAncestors lists the sites allowed to embed the public request form.
	FrameAncestors string
	// SourceURL is where people get the source of the version that runs here. The AGPL asks that of whoever changes it.
	SourceURL string
	// LicenceKey is the public half of the key that signs licences. It is set at build time, not here, and only in the
	// commercial edition.
	LicenceKey string
	// TwoStepOptional is only for the demo, whose passwords are public. It is not a setting.
	TwoStepOptional bool

	Workers       int
	PollInterval  time.Duration
	RetryBase     time.Duration
	MaxAttempts   int
	RecheckDelays []time.Duration
	// DeleteDelay is how long an approved deletion can still be cancelled.
	DeleteDelay time.Duration
	DueDays     int

	// AskReminderAfter is how long a question about consent waits before its one reminder.
	AskReminderAfter time.Duration
	// SessionLength is how long a sign-in lasts.
	SessionLength time.Duration
	// WhatsAppURL is Meta's address with the version. WhatsAppChatURL is where a link opens a chat; only the
	// demo changes it.
	WhatsAppURL     string
	WhatsAppChatURL string
	// TeamToolsURL takes every message meant for a team tool instead of the tool. Only the demo and tests set it.
	TeamToolsURL string

	SMTPAddr, SMTPUser, SMTPPassword, SMTPFrom string

	AnalyticsSink       string
	AnalyticsWebhookURL string
	AnalyticsSecret     string
	AnalyticsInterval   time.Duration
	BigQueryProject     string
	BigQueryDataset     string
	BigQueryTable       string
	BigQueryLocation    string
	BigQueryEndpoint    string
}

func Load() (Config, error) {
	var errs []error
	fail := func(name string, err error) { errs = append(errs, fmt.Errorf("%s: %w", name, err)) }

	duration := func(name, def string) time.Duration {
		d, err := time.ParseDuration(get(name, def))
		if err != nil || d <= 0 {
			fail(name, errors.New("must be a positive duration such as 30s or 24h"))
		}
		return d
	}
	number := func(name string, def int) int {
		n, err := strconv.Atoi(get(name, strconv.Itoa(def)))
		if err != nil || n <= 0 {
			fail(name, errors.New("must be a positive whole number"))
		}
		return n
	}
	boolean := func(name string, def bool) bool {
		b, err := strconv.ParseBool(get(name, strconv.FormatBool(def)))
		if err != nil {
			fail(name, errors.New("must be true or false"))
		}
		return b
	}

	c := Config{
		Addr:                 get("VOWTRO_ADDR", ":8080"),
		MetricsAddr:          get("VOWTRO_METRICS_ADDR", ""),
		DatabaseURL:          get("VOWTRO_DATABASE_URL", ""),
		OwnerDatabaseURL:     get("VOWTRO_OWNER_DATABASE_URL", ""),
		BaseURL:              strings.TrimRight(get("VOWTRO_BASE_URL", "http://localhost:8080"), "/"),
		AutoMigrate:          boolean("VOWTRO_AUTO_MIGRATE", true),
		TrustProxy:           boolean("VOWTRO_TRUST_PROXY", false),
		AllowPrivateNetworks: boolean("VOWTRO_ALLOW_PRIVATE_NETWORKS", true),
		BridgeURL:            strings.TrimRight(get("VOWTRO_BRIDGE_URL", ""), "/"),
		BridgeToken:          get("VOWTRO_BRIDGE_TOKEN", ""),
		SecretsDir:           get("VOWTRO_SECRETS_DIR", ""),
		EvidenceLog:          boolean("VOWTRO_EVIDENCE_LOG", false),
		FrameAncestors:       get("VOWTRO_FRAME_ANCESTORS", "'self'"),
		SourceURL:            get("VOWTRO_SOURCE_URL", "https://github.com/rivetron/vowtro"),
		Workers:              number("VOWTRO_WORKERS", 4),
		PollInterval:         duration("VOWTRO_POLL_INTERVAL", "1s"),
		RetryBase:            duration("VOWTRO_RETRY_BASE", "10s"),
		MaxAttempts:          number("VOWTRO_MAX_ATTEMPTS", 5),
		DueDays:              number("VOWTRO_DUE_DAYS", 30),
		AskReminderAfter:     duration("VOWTRO_ASK_REMINDER_AFTER", "168h"),
		SessionLength:        duration("VOWTRO_SESSION_LENGTH", "12h"),
		WhatsAppURL:          strings.TrimRight(get("VOWTRO_WHATSAPP_URL", "https://graph.facebook.com/v27.0"), "/"),
		WhatsAppChatURL:      strings.TrimRight(get("VOWTRO_WHATSAPP_CHAT_URL", "https://wa.me"), "/"),
		TeamToolsURL:         strings.TrimRight(get("VOWTRO_TEAM_TOOLS_URL", ""), "/"),
		SMTPAddr:             get("VOWTRO_SMTP_ADDR", ""),
		SMTPUser:             get("VOWTRO_SMTP_USER", ""),
		SMTPPassword:         get("VOWTRO_SMTP_PASSWORD", ""),
		SMTPFrom:             get("VOWTRO_SMTP_FROM", ""),
		AnalyticsSink:        get("VOWTRO_ANALYTICS_SINK", "local"),
		AnalyticsWebhookURL:  get("VOWTRO_ANALYTICS_WEBHOOK_URL", ""),
		AnalyticsSecret:      get("VOWTRO_ANALYTICS_WEBHOOK_SECRET", ""),
		AnalyticsInterval:    duration("VOWTRO_ANALYTICS_INTERVAL", "15m"),
		BigQueryProject:      get("VOWTRO_BIGQUERY_PROJECT", ""),
		BigQueryDataset:      get("VOWTRO_BIGQUERY_DATASET", ""),
		BigQueryTable:        get("VOWTRO_BIGQUERY_TABLE", "vowtro_events"),
		BigQueryLocation:     get("VOWTRO_BIGQUERY_LOCATION", ""),
		BigQueryEndpoint:     strings.TrimRight(get("VOWTRO_BIGQUERY_ENDPOINT", ""), "/"),
	}
	if c.SecretsDir != "" {
		if err := checkSecretsDir(c.SecretsDir); err != nil {
			fail("VOWTRO_SECRETS_DIR", err)
		}
	}
	c.SecureCookies = strings.HasPrefix(c.BaseURL, "https://")

	for _, part := range strings.Split(get("VOWTRO_RECHECK_DELAYS", "24h,168h,720h"), ",") {
		d, err := time.ParseDuration(strings.TrimSpace(part))
		if err != nil || d <= 0 {
			fail("VOWTRO_RECHECK_DELAYS", errors.New("must be a comma-separated list such as 24h,168h,720h"))
			break
		}
		c.RecheckDelays = append(c.RecheckDelays, d)
	}

	if d, err := time.ParseDuration(get("VOWTRO_DELETE_DELAY", "1h")); err != nil || d < 0 || d > 7*24*time.Hour {
		fail("VOWTRO_DELETE_DELAY", errors.New("must be a time such as 1h or 30m, at most 168h, or 0s to delete at once"))
	} else {
		c.DeleteDelay = d
	}
	if c.SessionLength > 30*24*time.Hour {
		fail("VOWTRO_SESSION_LENGTH", errors.New("must be 720h or less"))
	}
	if c.MetricsAddr != "" && c.MetricsAddr == c.Addr {
		fail("VOWTRO_METRICS_ADDR", errors.New("must be another address than VOWTRO_ADDR"))
	}
	if !strings.HasPrefix(c.SourceURL, "https://") && !strings.HasPrefix(c.SourceURL, "http://") {
		fail("VOWTRO_SOURCE_URL", errors.New("must be a web address, where people find the source of the version you run"))
	}
	if c.DatabaseURL == "" {
		fail("VOWTRO_DATABASE_URL", errors.New("is required"))
	}
	if c.BridgeURL != "" && len(c.BridgeToken) < 16 {
		fail("VOWTRO_BRIDGE_TOKEN", errors.New("needs at least 16 characters, the same ones as BRIDGE_TOKEN of the bridge"))
	}
	key, err := base64.StdEncoding.DecodeString(get("VOWTRO_SECRET_KEY", ""))
	if err != nil || len(key) < 32 {
		fail("VOWTRO_SECRET_KEY", errors.New("must be at least 32 random bytes in base64; create one with: openssl rand -base64 32"))
	}
	c.SecretKey = key
	if old := get("VOWTRO_OLD_SECRET_KEY", ""); old != "" {
		if c.OldSecretKey, err = base64.StdEncoding.DecodeString(old); err != nil {
			fail("VOWTRO_OLD_SECRET_KEY", errors.New("must be the key as it was in VOWTRO_SECRET_KEY"))
		}
	}

	switch c.AnalyticsSink {
	case "local":
	case "webhook":
		if c.AnalyticsWebhookURL == "" {
			fail("VOWTRO_ANALYTICS_WEBHOOK_URL", errors.New("is required for the webhook sink"))
		}
	case "bigquery":
		if c.BigQueryProject == "" || c.BigQueryDataset == "" {
			fail("VOWTRO_BIGQUERY_PROJECT and VOWTRO_BIGQUERY_DATASET", errors.New("are required for the bigquery sink"))
		}
	default:
		fail("VOWTRO_ANALYTICS_SINK", errors.New("must be local, webhook or bigquery"))
	}
	return c, errors.Join(errs...)
}

// Backup is what the backup container needs besides the rest.
type Backup struct {
	// Folder is where the files go, and Passphrase what opens them: VOWTRO_SECRET_KEY as it is written.
	Folder, Passphrase string
	// At is the time of day in UTC, and Keep the number of days that a file stays in the folder.
	At           time.Duration
	Keep         int
	JournalEvery time.Duration
	// Try restores each backup next to the real database, which needs a login that may create databases.
	Try bool
	// URL is a bucket of any S3 storage, with a folder in it if you like. Vowtro only ever adds files there.
	URL, Region, Key, Secret string
}

func LoadBackup() (Backup, error) {
	b := Backup{Folder: get("VOWTRO_BACKUP_FOLDER", "/backups"), Passphrase: get("VOWTRO_SECRET_KEY", ""), URL: strings.TrimRight(get("VOWTRO_BACKUP_S3_URL", ""), "/"),
		Region: get("VOWTRO_BACKUP_S3_REGION", "us-east-1"), Key: get("VOWTRO_BACKUP_S3_KEY", ""), Secret: get("VOWTRO_BACKUP_S3_SECRET", "")}
	at, err := time.Parse("15:04", get("VOWTRO_BACKUP_AT", "02:30"))
	if err != nil {
		return b, errors.New("VOWTRO_BACKUP_AT: must be a time of day in UTC such as 02:30")
	}
	b.At = time.Duration(at.Hour())*time.Hour + time.Duration(at.Minute())*time.Minute
	if b.Keep, err = strconv.Atoi(get("VOWTRO_BACKUP_KEEP_DAYS", "30")); err != nil || b.Keep < 1 {
		return b, errors.New("VOWTRO_BACKUP_KEEP_DAYS: must be a positive whole number")
	}
	if b.JournalEvery, err = time.ParseDuration(get("VOWTRO_JOURNAL_EVERY", "5m")); err != nil || b.JournalEvery <= 0 {
		return b, errors.New("VOWTRO_JOURNAL_EVERY: must be a time such as 5m")
	}
	if b.Try, err = strconv.ParseBool(get("VOWTRO_BACKUP_TRY", "true")); err != nil {
		return b, errors.New("VOWTRO_BACKUP_TRY: must be true or false")
	}
	if b.URL != "" && (b.Key == "" || b.Secret == "") {
		return b, errors.New("VOWTRO_BACKUP_S3_KEY and VOWTRO_BACKUP_S3_SECRET: are required with VOWTRO_BACKUP_S3_URL")
	}
	return b, nil
}

// checkSecretsDir keeps Vowtro's own secrets out of the folder that admins can name files from. Otherwise an admin could
// send the encryption key to an address of their choice.
func checkSecretsDir(dir string) error {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return errors.New("must be a folder that Vowtro can read")
	}
	for _, setting := range os.Environ() {
		name, path, _ := strings.Cut(setting, "=")
		if !strings.HasPrefix(name, "VOWTRO_") || !strings.HasSuffix(name, "_FILE") || path == "" {
			continue
		}
		if own, err := os.Stat(filepath.Dir(path)); err == nil && os.SameFile(own, info) {
			return fmt.Errorf("must be another folder than the one with %s, because admins can use every file in it", name)
		}
	}
	return nil
}

// get reads NAME, or the file named by NAME_FILE so Docker and Kubernetes secrets work.
func get(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	if path := os.Getenv(name + "_FILE"); path != "" {
		if b, err := os.ReadFile(path); err == nil {
			return strings.TrimSpace(string(b))
		}
	}
	return def
}
