package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

const (
	maxOpenConns    = 10
	maxIdleConns    = 5
	connMaxLifetime = 30 * time.Minute
	connMaxIdleTime = 5 * time.Minute
	connectTimeout  = 5 * time.Second
	pingTimeout     = 5 * time.Second
)

var (
	keywordSSLMode  = regexp.MustCompile(`(?i)(?:^|\s)sslmode\s*=\s*'?([a-z-]+)'?`)
	keywordPassword = regexp.MustCompile(`(?i)(?:^|\s)password\s*=\s*('(?:[^']|'')*'|[^\s]+)`)
)

// Pinger is anything readiness can ping. Stores adapt to it.
// Pool implements it, so pass the pool directly.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Pool wraps sql.DB so it matches Pinger.
// Keep one type for ping, query, and close.
type Pool struct {
	*sql.DB
}

// Ping implements Pinger via PingContext.
func (p *Pool) Ping(ctx context.Context) error { return p.DB.PingContext(ctx) }

// NoopPinger always reports healthy. Use only in tests.
type NoopPinger struct{}

// Ping implements Pinger.
func (NoopPinger) Ping(context.Context) error { return nil }

// Open builds a Postgres pool and verifies it with one ping.
// Fail-fast: return error when DSN empty or ping fails.
func Open(ctx context.Context, dsn string) (*Pool, error) {
	cfg, err := parseConfig(dsn)
	if err != nil {
		return nil, err
	}
	return open(ctx, cfg, dsn)
}

// OpenForMigrations rejects the transaction pooler before connecting.
func OpenForMigrations(ctx context.Context, dsn string) (*Pool, error) {
	cfg, err := migrationConfig(dsn)
	if err != nil {
		return nil, err
	}
	return open(ctx, cfg, dsn)
}

func migrationConfig(dsn string) (*pgx.ConnConfig, error) {
	cfg, err := parseConfig(dsn)
	if err != nil {
		return nil, err
	}
	if cfg.Port == 6543 {
		return nil, errors.New("db: migrations cannot use transaction pooler port 6543; use port 5432")
	}
	return cfg, nil
}

func open(ctx context.Context, cfg *pgx.ConnConfig, dsn string) (*Pool, error) {
	// Pooler-safe exec mode. A transaction pooler (Supabase port 6543) reuses
	// backend sessions across clients, so a named prepared statement left on a
	// session makes the next client's prepare fail with 42P05. CacheDescribe
	// keeps the extended protocol and the client-side description cache, but
	// sends the statement unnamed.
	cfg.DefaultQueryExecMode = pgx.QueryExecModeCacheDescribe
	if cfg.ConnectTimeout <= 0 {
		cfg.ConnectTimeout = connectTimeout
	}
	raw := stdlib.OpenDB(*cfg)
	raw.SetMaxOpenConns(maxOpenConns)
	raw.SetMaxIdleConns(maxIdleConns)
	raw.SetConnMaxLifetime(connMaxLifetime)
	raw.SetConnMaxIdleTime(connMaxIdleTime)

	pool := &Pool{DB: raw}
	pingCtx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		_ = pool.Close()
		return nil, fmt.Errorf("db: ping: %w", redactError(err, dsn))
	}
	return pool, nil
}

func parseConfig(dsn string) (*pgx.ConnConfig, error) {
	dsn = strings.TrimSpace(dsn)
	if dsn == "" {
		return nil, errors.New("db: DB_URL is empty")
	}
	prepared, err := prepareDSN(dsn)
	if err != nil {
		return nil, err
	}
	cfg, err := pgx.ParseConfig(prepared)
	if err != nil {
		return nil, fmt.Errorf("db: parse DSN: %w", redactError(err, dsn))
	}
	if err := checkTLS(cfg); err != nil {
		return nil, err
	}
	if cfg.ConnectTimeout <= 0 {
		cfg.ConnectTimeout = connectTimeout
	}
	return cfg, nil
}

func prepareDSN(dsn string) (string, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return "", fmt.Errorf("db: parse DSN: %w", redactError(err, dsn))
	}
	local := hostsLocal(cfg.Host)
	for _, fb := range cfg.Fallbacks {
		if !hostsLocal(fb.Host) {
			local = false
			break
		}
	}
	if local {
		return dsn, nil
	}
	if mode, ok := dsnSSLMode(dsn); ok {
		if !secureSSLMode(mode) {
			return "", fmt.Errorf("db: sslmode %q is not allowed for remote database host %q; use require, verify-ca, or verify-full", mode, cfg.Host)
		}
		return dsn, nil
	}
	if secureSSLMode(os.Getenv("PGSSLMODE")) {
		return dsn, nil
	}
	return appendSSLMode(dsn, "require"), nil
}

func checkTLS(cfg *pgx.ConnConfig) error {
	if !hostsLocal(cfg.Host) && cfg.TLSConfig == nil {
		return errors.New("db: TLS is required for remote database connections")
	}
	for _, fb := range cfg.Fallbacks {
		if !hostsLocal(fb.Host) && fb.TLSConfig == nil {
			return errors.New("db: plaintext fallback is not allowed for remote database connections")
		}
	}
	return nil
}

func hostsLocal(host string) bool {
	for _, h := range strings.Split(host, ",") {
		if !isLocalHost(h) {
			return false
		}
	}
	return true
}

func isLocalHost(host string) bool {
	h := strings.TrimSpace(host)
	if h == "" || strings.HasPrefix(h, "/") {
		return true
	}
	h = strings.Trim(h, "[]")
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func secureSSLMode(mode string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "require", "verify-ca", "verify-full":
		return true
	default:
		return false
	}
}

func dsnSSLMode(dsn string) (string, bool) {
	if isURLDSN(dsn) {
		u, err := url.Parse(dsn)
		if err != nil {
			return "", false
		}
		q := u.Query()
		if !q.Has("sslmode") {
			return "", false
		}
		return q.Get("sslmode"), true
	}
	match := keywordSSLMode.FindStringSubmatch(dsn)
	if len(match) != 2 {
		return "", false
	}
	return match[1], true
}

func isURLDSN(dsn string) bool {
	lower := strings.ToLower(strings.TrimSpace(dsn))
	return strings.HasPrefix(lower, "postgres://") || strings.HasPrefix(lower, "postgresql://")
}

func appendSSLMode(dsn, mode string) string {
	dsn = strings.TrimSpace(dsn)
	if isURLDSN(dsn) {
		if strings.HasSuffix(dsn, "?") {
			return dsn + "sslmode=" + mode
		}
		sep := "?"
		if strings.Contains(dsn, "?") {
			sep = "&"
		}
		return dsn + sep + "sslmode=" + mode
	}
	return dsn + " sslmode=" + mode
}

func redactError(err error, dsn string) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if dsn != "" {
		msg = strings.ReplaceAll(msg, dsn, "[redacted]")
	}
	for _, secret := range dsnSecrets(dsn) {
		if secret != "" {
			msg = strings.ReplaceAll(msg, secret, "[redacted]")
		}
	}
	return errors.New(msg)
}

func dsnSecrets(dsn string) []string {
	secrets := make([]string, 0, 3)
	if isURLDSN(dsn) {
		if u, err := url.Parse(dsn); err == nil && u.User != nil {
			if p, ok := u.User.Password(); ok && p != "" {
				secrets = append(secrets, p)
			}
		}
		if scheme := strings.Index(dsn, "://"); scheme >= 0 {
			rest := dsn[scheme+3:]
			if at := strings.Index(rest, "@"); at > 0 {
				userinfo := rest[:at]
				if colon := strings.Index(userinfo, ":"); colon >= 0 && colon+1 < len(userinfo) {
					secrets = append(secrets, userinfo[colon+1:])
				}
			}
		}
	}
	if match := keywordPassword.FindStringSubmatch(dsn); len(match) == 2 {
		password := strings.TrimSpace(match[1])
		if len(password) >= 2 && password[0] == '\'' && password[len(password)-1] == '\'' {
			password = strings.ReplaceAll(password[1:len(password)-1], "''", "'")
		}
		if password != "" {
			secrets = append(secrets, password)
		}
	}
	return secrets
}
