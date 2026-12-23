package db

import (
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestParseConfigRequiresTLSForRemoteHost(t *testing.T) {
	dsn := "postgres://postgres:topsecret@aws-0-ap-northeast-2.pooler.supabase.com:6543/postgres"
	cfg, err := parseConfig(dsn)
	if err != nil {
		t.Fatalf("parseConfig() error = %v", err)
	}
	if cfg.TLSConfig == nil {
		t.Fatal("TLSConfig = nil, want TLS enabled")
	}
	if len(cfg.Fallbacks) != 0 {
		t.Fatalf("Fallbacks = %d, want 0", len(cfg.Fallbacks))
	}
}

func TestPrepareDSNAddsRequireForRemote(t *testing.T) {
	t.Setenv("PGSSLMODE", "prefer")
	cases := []struct {
		dsn  string
		want string
	}{
		{"postgres://u:p@db.example.com:5432/postgres", "sslmode=require"},
		{"postgres://u:p@db.example.com:5432/postgres?application_name=api", "&sslmode=require"},
		{"host=db.example.com port=5432 user=u password=p dbname=postgres", " sslmode=require"},
	}
	for _, tc := range cases {
		got, err := prepareDSN(tc.dsn)
		if err != nil {
			t.Fatalf("prepareDSN(%q) error = %v", tc.dsn, err)
		}
		if !strings.HasSuffix(got, tc.want) {
			t.Fatalf("prepareDSN(%q) = %q, want suffix %q", tc.dsn, got, tc.want)
		}
	}
}

func TestPrepareDSNOverridesInsecureEnvironmentMode(t *testing.T) {
	t.Setenv("PGSSLMODE", "disable")
	got, err := prepareDSN("postgres://u:p@db.example.com:5432/postgres")
	if err != nil {
		t.Fatalf("prepareDSN() error = %v", err)
	}
	if !strings.HasSuffix(got, "sslmode=require") {
		t.Fatalf("prepareDSN() = %q, want require suffix", got)
	}
}

func TestPrepareDSNKeepsSecureEnvironmentMode(t *testing.T) {
	t.Setenv("PGSSLMODE", "verify-full")
	dsn := "postgres://u:p@db.example.com:5432/postgres"
	got, err := prepareDSN(dsn)
	if err != nil {
		t.Fatalf("prepareDSN() error = %v", err)
	}
	if got != dsn {
		t.Fatalf("prepareDSN() = %q, want unchanged %q", got, dsn)
	}
}

func TestPrepareDSNRejectsInsecureRemoteModes(t *testing.T) {
	for _, mode := range []string{"disable", "allow", "prefer"} {
		t.Run(mode, func(t *testing.T) {
			dsn := "postgres://postgres:topsecret@db.example.com:5432/postgres?sslmode=" + mode
			_, err := prepareDSN(dsn)
			if err == nil {
				t.Fatalf("prepareDSN(%s) error = nil, want rejection", mode)
			}
			if !strings.Contains(err.Error(), mode) {
				t.Fatalf("error = %v, want sslmode %q mentioned", err, mode)
			}
			if strings.Contains(err.Error(), "topsecret") {
				t.Fatalf("error leaked password: %v", err)
			}
		})
	}
}

func TestLocalDSNsAllowInsecureSSLMode(t *testing.T) {
	for _, dsn := range []string{
		"postgres://u:p@localhost:5432/postgres?sslmode=disable",
		"postgres://u:p@127.0.0.1:5432/postgres?sslmode=prefer",
		"host=/private/tmp port=5432 user=u dbname=postgres sslmode=disable",
	} {
		cfg, err := parseConfig(dsn)
		if err != nil {
			t.Fatalf("parseConfig(%q) error = %v", dsn, err)
		}
		if cfg.Host == "" {
			t.Fatalf("parseConfig(%q) Host empty", dsn)
		}
	}
}

func TestMigrationConfigRejectsTransactionPooler(t *testing.T) {
	dsn := "postgres://postgres:topsecret@aws-0-ap-northeast-2.pooler.supabase.com:6543/postgres?sslmode=require"
	_, err := migrationConfig(dsn)
	if err == nil {
		t.Fatal("migrationConfig() error = nil, want rejection")
	}
	if !strings.Contains(err.Error(), "6543") {
		t.Fatalf("error = %v, want port 6543 mentioned", err)
	}
	if strings.Contains(err.Error(), "topsecret") {
		t.Fatalf("error leaked password: %v", err)
	}
}

func TestMigrationConfigAcceptsSessionPort(t *testing.T) {
	dsn := "postgres://postgres:topsecret@db.example.com:5432/postgres?sslmode=require"
	cfg, err := migrationConfig(dsn)
	if err != nil {
		t.Fatalf("migrationConfig() error = %v", err)
	}
	if cfg.Port != 5432 {
		t.Fatalf("Port = %d, want 5432", cfg.Port)
	}
}

func TestCheckTLSRejectsPlaintextRemoteFallback(t *testing.T) {
	cfg, err := pgx.ParseConfig("postgres://u:p@db.example.com:5432/postgres?sslmode=require")
	if err != nil {
		t.Fatalf("ParseConfig() error = %v", err)
	}
	cfg.Fallbacks = []*pgconn.FallbackConfig{{Host: "fallback.example.com", Port: 5432}}
	if err := checkTLS(cfg); err == nil {
		t.Fatal("checkTLS() error = nil, want rejection")
	}
}

func TestRedactErrorHidesURLPassword(t *testing.T) {
	dsn := "postgres://postgres:topsecret@db.example.com:5432/postgres"
	err := redactError(errors.New("connect failed: "+dsn), dsn)
	if strings.Contains(err.Error(), "topsecret") || strings.Contains(err.Error(), dsn) {
		t.Fatalf("error leaked credentials: %v", err)
	}
	if !strings.Contains(err.Error(), "[redacted]") {
		t.Fatalf("error = %v, want redaction marker", err)
	}
}

func TestRedactErrorHidesKeywordPassword(t *testing.T) {
	dsn := "host=db.example.com password='top secret' user=u"
	err := redactError(errors.New("connect failed: password='top secret'"), dsn)
	if strings.Contains(err.Error(), "top secret") {
		t.Fatalf("error leaked password: %v", err)
	}
}
