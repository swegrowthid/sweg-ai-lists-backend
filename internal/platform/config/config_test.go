package config

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

// TestLoadSMTPConfigTrimsAndKeepsPasswordVerbatim proves SMTP values arrive
// from env ready for the mailer: host, port, username, and MAIL_FROM are
// trimmed, but the password is used exactly as set.
func TestLoadSMTPConfigTrimsAndKeepsPasswordVerbatim(t *testing.T) {
	t.Setenv("SMTP_HOST", "  smtp.sumopod.com  ")
	t.Setenv("SMTP_PORT", " 587 ")
	t.Setenv("SMTP_USERNAME", " user@smtp.test ")
	t.Setenv("SMTP_PASSWORD", "  raw password, keep spaces  ")
	t.Setenv("MAIL_FROM", " swegai <noreply@ai-sweg.my.id> ")

	cfg := Load()

	if cfg.SMTPHost != "smtp.sumopod.com" {
		t.Fatalf("SMTPHost = %q, want smtp.sumopod.com", cfg.SMTPHost)
	}
	if cfg.SMTPPort != "587" {
		t.Fatalf("SMTPPort = %q, want 587", cfg.SMTPPort)
	}
	if cfg.SMTPUsername != "user@smtp.test" {
		t.Fatalf("SMTPUsername = %q, want user@smtp.test", cfg.SMTPUsername)
	}
	if cfg.SMTPPassword != "  raw password, keep spaces  " {
		t.Fatalf("SMTPPassword = %q, want the raw value with spaces", cfg.SMTPPassword)
	}
	if cfg.MailFrom != "swegai <noreply@ai-sweg.my.id>" {
		t.Fatalf("MailFrom = %q, want the trimmed sender", cfg.MailFrom)
	}
}

// TestLoadSMTPPortDefaultsTo465 proves an empty or blank SMTP_PORT falls back
// to the implicit TLS port.
func TestLoadSMTPPortDefaultsTo465(t *testing.T) {
	for _, raw := range []string{"", "   "} {
		t.Run("raw="+raw, func(t *testing.T) {
			t.Setenv("SMTP_PORT", raw)
			if got := Load().SMTPPort; got != "465" {
				t.Fatalf("SMTPPort = %q, want 465", got)
			}
		})
	}
}

// TestLoadHasNoJetEmailAPIKey guards the provider switch: the JetEmail setting
// must not come back.
func TestLoadHasNoJetEmailAPIKey(t *testing.T) {
	if _, ok := reflect.TypeOf(Config{}).FieldByName("JetEmailAPIKey"); ok {
		t.Fatal("Config still has a JetEmailAPIKey field")
	}
}

func TestLoadToolsConfigDefaults(t *testing.T) {
	t.Setenv("TOOLS_SOURCE", "")
	t.Setenv("TOOLS_SYNC_INTERVAL", "")

	cfg := Load()

	if cfg.ToolsSource != "" {
		t.Fatalf("ToolsSource = %q, want empty", cfg.ToolsSource)
	}
	if cfg.ToolsSyncInterval != 24*time.Hour {
		t.Fatalf("ToolsSyncInterval = %v, want 24h", cfg.ToolsSyncInterval)
	}
}

func TestLoadToolsConfigTrimsAndParsesInterval(t *testing.T) {
	t.Setenv("TOOLS_SOURCE", "  ./tools-markdown  ")
	t.Setenv("TOOLS_SYNC_INTERVAL", "  30m  ")

	cfg := Load()

	if cfg.ToolsSource != "./tools-markdown" {
		t.Fatalf("ToolsSource = %q, want ./tools-markdown", cfg.ToolsSource)
	}
	if cfg.ToolsSyncInterval != 30*time.Minute {
		t.Fatalf("ToolsSyncInterval = %v, want 30m", cfg.ToolsSyncInterval)
	}
}

func TestLoadToolsSyncIntervalRejectsInvalidAndNonPositive(t *testing.T) {
	for _, raw := range []string{"", "   ", "not-a-duration", "0", "0s", "-1h"} {
		t.Run("raw="+raw, func(t *testing.T) {
			t.Setenv("TOOLS_SYNC_INTERVAL", raw)
			if got := Load().ToolsSyncInterval; got != 24*time.Hour {
				t.Fatalf("ToolsSyncInterval = %v, want 24h", got)
			}
		})
	}
}

func TestLoadMigrateDBURLAndFallback(t *testing.T) {
	t.Setenv("DB_URL", " postgres://app:secret@db.example.com:5432/postgres ")
	t.Setenv("MIGRATE_DB_URL", " postgres://migrate:secret@db.example.com:5432/postgres ")

	cfg := Load()
	if cfg.MigrateDBURL != "postgres://migrate:secret@db.example.com:5432/postgres" {
		t.Fatalf("MigrateDBURL = %q, want trimmed migrate URL", cfg.MigrateDBURL)
	}
	if cfg.MigrationDBURL() != cfg.MigrateDBURL {
		t.Fatalf("MigrationDBURL() = %q, want MIGRATE_DB_URL", cfg.MigrationDBURL())
	}

	t.Setenv("MIGRATE_DB_URL", " ")
	cfg = Load()
	if cfg.MigrationDBURL() != strings.TrimSpace(cfg.DBURL) {
		t.Fatalf("MigrationDBURL() = %q, want DB_URL fallback", cfg.MigrationDBURL())
	}
}
