package config

import (
	"os"
	"strings"
	"time"
)

// Config holds process-level settings.
// Load reads env once at the edge. Inside the graph, trust Config.
type Config struct {
	Addr         string
	Env          string
	Version      string
	Service      string
	LogLevel     string
	DBURL        string
	MigrateDBURL string
	DocsUI       bool

	// Browser origins allowed to call the API cross-site, e.g. the static
	// frontend host. Empty means no CORS headers: same-host callers only.
	CORSOrigins []string

	JWTSecret     string
	JWTAccessTTL  time.Duration
	JWTRefreshTTL time.Duration

	SMTPHost     string
	SMTPPort     string
	SMTPUsername string
	SMTPPassword string
	MailFrom     string

	MagicLinkTTL     time.Duration
	MagicLinkBaseURL string

	// The swegrowth.id Supabase project. Both set turns on POST /auth/supabase.
	// The publishable key is public by design; it only names the project.
	SupabaseURL            string
	SupabasePublishableKey string

	ToolsSource       string
	ToolsSyncInterval time.Duration
}

// Load builds Config from environment with safe defaults.
// It sources .env from the working dir first; real env always wins.
func Load() Config {
	loadDotEnv(".env")
	addr := strings.TrimSpace(os.Getenv("APP_ADDR"))
	if addr == "" {
		addr = ":8080"
	}
	env := strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV")))
	if env == "" {
		env = "dev"
	}
	version := strings.TrimSpace(os.Getenv("APP_VERSION"))
	if version == "" {
		version = "dev"
	}
	service := strings.TrimSpace(os.Getenv("APP_SERVICE"))
	if service == "" {
		service = "sweg-ai-lists-backend"
	}
	level := strings.ToLower(strings.TrimSpace(os.Getenv("APP_LOG_LEVEL")))
	dbURL := strings.TrimSpace(os.Getenv("DB_URL"))
	migrateDBURL := strings.TrimSpace(os.Getenv("MIGRATE_DB_URL"))
	smtpPort := strings.TrimSpace(os.Getenv("SMTP_PORT"))
	if smtpPort == "" {
		smtpPort = "465"
	}
	return Config{
		Addr:             addr,
		Env:              env,
		Version:          version,
		Service:          service,
		LogLevel:         level,
		DBURL:            dbURL,
		MigrateDBURL:     migrateDBURL,
		DocsUI:           boolEnv("DOCS_UI", env != "prod"),
		CORSOrigins:      listEnv("CORS_ORIGINS"),
		JWTSecret:        strings.TrimSpace(os.Getenv("JWT_SECRET")),
		JWTAccessTTL:     durationEnv("JWT_ACCESS_TTL", 24*time.Hour),
		JWTRefreshTTL:    durationEnv("JWT_REFRESH_TTL", 7*24*time.Hour),
		SMTPHost:         strings.TrimSpace(os.Getenv("SMTP_HOST")),
		SMTPPort:         smtpPort,
		SMTPUsername:     strings.TrimSpace(os.Getenv("SMTP_USERNAME")),
		SMTPPassword:     os.Getenv("SMTP_PASSWORD"),
		MailFrom:         strings.TrimSpace(os.Getenv("MAIL_FROM")),
		MagicLinkTTL:     durationEnv("MAGIC_LINK_TTL", 15*time.Minute),
		MagicLinkBaseURL: strings.TrimSpace(os.Getenv("MAGIC_LINK_BASE_URL")),

		SupabaseURL:            strings.TrimSpace(os.Getenv("SUPABASE_URL")),
		SupabasePublishableKey: strings.TrimSpace(os.Getenv("SUPABASE_PUBLISHABLE_KEY")),

		ToolsSource:       strings.TrimSpace(os.Getenv("TOOLS_SOURCE")),
		ToolsSyncInterval: durationEnv("TOOLS_SYNC_INTERVAL", 24*time.Hour),
	}
}

// durationEnv reads a positive Go duration from env, falling back on empty, invalid, or <= 0.
func durationEnv(key string, fallback time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return fallback
	}
	return d
}

// listEnv reads a comma-separated env into a slice, dropping blank items.
func listEnv(key string) []string {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return nil
	}
	out := make([]string, 0, 4)
	for _, part := range strings.Split(raw, ",") {
		if v := strings.TrimSpace(part); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// boolEnv reads a boolean from env, falling back on empty or invalid.
func boolEnv(key string, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "on", "yes":
		return true
	case "0", "false", "off", "no":
		return false
	}
	return fallback
}

// MigrationDBURL returns MIGRATE_DB_URL, falling back to DB_URL.
func (c Config) MigrationDBURL() string {
	if v := strings.TrimSpace(c.MigrateDBURL); v != "" {
		return v
	}
	return strings.TrimSpace(c.DBURL)
}

// IsProd reports production mode for logger and handler behavior.
func (c Config) IsProd() bool { return c.Env == "prod" }
