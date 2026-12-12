package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/swegrowthid/sweg-ai-lists-backend/internal/auth"
	"github.com/swegrowthid/sweg-ai-lists-backend/internal/platform/config"
	"github.com/swegrowthid/sweg-ai-lists-backend/internal/post"
)

// newTestApp builds the production graph through app.New with R swapped: a nil
// pool makes every store in-memory, so no test opens Postgres. Same graph as
// production, different dependencies.
func newTestApp(t *testing.T) *App {
	t.Helper()
	cfg := config.Config{
		Service:       "sweg-ai-test",
		Env:           "test",
		Version:       "test",
		JWTSecret:     "test-secret-for-app-tests",
		JWTAccessTTL:  24 * time.Hour,
		JWTRefreshTTL: 24 * time.Hour,
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(cfg, log, nil)
}

// doJSON sends one JSON request through the app handler and records the reply.
func doJSON(t *testing.T, handler http.Handler, method, path, body, bearer string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	return res
}

// TestAppEndToEndWithMemoryStores walks the full production graph with
// in-memory stores: register, login, create a category, create a post, then
// read the post back. It proves the app.New wiring is correct and that the
// whole path runs without a database.
func TestAppEndToEndWithMemoryStores(t *testing.T) {
	handler := newTestApp(t).Handler()

	res := doJSON(t, handler, http.MethodPost, "/users/register",
		`{"username":"apptest","email":"apptest@example.com","password":"password"}`, "")
	if res.Code != http.StatusCreated {
		t.Fatalf("register status = %d, want %d; body = %s", res.Code, http.StatusCreated, res.Body.String())
	}

	res = doJSON(t, handler, http.MethodPost, "/auth/login",
		`{"identifier":"apptest","password":"password"}`, "")
	if res.Code != http.StatusOK {
		t.Fatalf("login status = %d, want %d; body = %s", res.Code, http.StatusOK, res.Body.String())
	}
	var pair auth.Pair
	if err := json.Unmarshal(res.Body.Bytes(), &pair); err != nil {
		t.Fatalf("decode login response: %v", err)
	}
	if pair.AccessToken == "" {
		t.Fatal("login response misses the access token")
	}

	res = doJSON(t, handler, http.MethodGet, "/users/me", "", pair.AccessToken)
	if res.Code != http.StatusOK {
		t.Fatalf("profile status = %d, want %d; body = %s", res.Code, http.StatusOK, res.Body.String())
	}
	var profile struct {
		ID        string   `json:"id"`
		Providers []string `json:"providers"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &profile); err != nil {
		t.Fatalf("decode profile response: %v", err)
	}
	if profile.ID == "" || profile.Providers == nil || len(profile.Providers) != 0 {
		t.Fatalf("profile = %+v, want an id and empty providers", profile)
	}

	res = doJSON(t, handler, http.MethodPost, "/categories",
		`{"slug":"coding-agent","name":"Coding Agent"}`, pair.AccessToken)
	if res.Code != http.StatusCreated {
		t.Fatalf("create category status = %d, want %d; body = %s", res.Code, http.StatusCreated, res.Body.String())
	}

	res = doJSON(t, handler, http.MethodPost, "/categories",
		`{"slug":"claude-code","name":"Claude Code","parent":"coding-agent"}`, pair.AccessToken)
	if res.Code != http.StatusCreated {
		t.Fatalf("create derivative status = %d, want %d; body = %s", res.Code, http.StatusCreated, res.Body.String())
	}
	var derivative post.Category
	if err := json.Unmarshal(res.Body.Bytes(), &derivative); err != nil {
		t.Fatalf("decode derivative response: %v", err)
	}
	if derivative.ParentSlug == nil || *derivative.ParentSlug != "coding-agent" {
		t.Fatalf("derivative parent_slug = %v, want coding-agent", derivative.ParentSlug)
	}

	res = doJSON(t, handler, http.MethodPost, "/posts", `{
		"slug": "setup-claude-code",
		"title": "Setup Claude Code",
		"category": "coding-agent",
		"derivative": "claude-code",
		"value": "# Intro"
	}`, pair.AccessToken)
	if res.Code != http.StatusCreated {
		t.Fatalf("create post status = %d, want %d; body = %s", res.Code, http.StatusCreated, res.Body.String())
	}
	var created post.Post
	if err := json.Unmarshal(res.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create post response: %v", err)
	}
	if len(created.Items) != 1 || created.Items[0].Value != "# Intro" {
		t.Fatalf("created items = %+v, want the one item with the sent value", created.Items)
	}
	if len(created.Categories) != 2 || created.Categories[0].Slug != "coding-agent" || created.Categories[1].Slug != "claude-code" {
		t.Fatalf("created categories = %+v, want the category then its derivative", created.Categories)
	}

	res = doJSON(t, handler, http.MethodGet, "/posts/setup-claude-code", "", "")
	if res.Code != http.StatusOK {
		t.Fatalf("get post status = %d, want %d; body = %s", res.Code, http.StatusOK, res.Body.String())
	}
	var found post.Post
	if err := json.Unmarshal(res.Body.Bytes(), &found); err != nil {
		t.Fatalf("decode get post response: %v", err)
	}
	if found.ID != created.ID {
		t.Fatalf("detail id = %q, want %q", found.ID, created.ID)
	}
	if len(found.Items) != 1 || found.Items[0].Value != "# Intro" {
		t.Fatalf("detail items = %+v, want the one item with the sent value", found.Items)
	}

	res = doJSON(t, handler, http.MethodGet, "/posts?category=coding-agent", "", "")
	if res.Code != http.StatusOK {
		t.Fatalf("list posts status = %d, want %d; body = %s", res.Code, http.StatusOK, res.Body.String())
	}
	var byParent []post.Post
	if err := json.Unmarshal(res.Body.Bytes(), &byParent); err != nil {
		t.Fatalf("decode list response: %v", err)
	}
	if len(byParent) != 1 || byParent[0].Slug != "setup-claude-code" {
		t.Fatalf("list by parent = %+v, want the post in its derivative", byParent)
	}

	res = doJSON(t, handler, http.MethodGet, "/posts?category=claude-code", "", "")
	if res.Code != http.StatusOK {
		t.Fatalf("list by derivative status = %d, want %d; body = %s", res.Code, http.StatusOK, res.Body.String())
	}
	var byDerivative []post.Post
	if err := json.Unmarshal(res.Body.Bytes(), &byDerivative); err != nil {
		t.Fatalf("decode derivative list response: %v", err)
	}
	if len(byDerivative) != 1 || byDerivative[0].Slug != "setup-claude-code" {
		t.Fatalf("list by derivative = %+v, want the derivative post", byDerivative)
	}
}

// TestAppChangePasswordRevokesSessions walks the production graph: register,
// login, change password, then proves the old refresh token is dead, the old
// password no longer works, and the new password logs in.
func TestAppChangePasswordRevokesSessions(t *testing.T) {
	handler := newTestApp(t).Handler()

	res := doJSON(t, handler, http.MethodPost, "/users/register",
		`{"username":"pwdtest","email":"pwdtest@example.com","password":"old-password"}`, "")
	if res.Code != http.StatusCreated {
		t.Fatalf("register status = %d, want %d; body = %s", res.Code, http.StatusCreated, res.Body.String())
	}

	res = doJSON(t, handler, http.MethodPost, "/auth/login",
		`{"identifier":"pwdtest","password":"old-password"}`, "")
	if res.Code != http.StatusOK {
		t.Fatalf("login status = %d, want %d; body = %s", res.Code, http.StatusOK, res.Body.String())
	}
	var pair auth.Pair
	if err := json.Unmarshal(res.Body.Bytes(), &pair); err != nil {
		t.Fatalf("decode login response: %v", err)
	}

	res = doJSON(t, handler, http.MethodPut, "/users/password",
		`{"current_password":"old-password","new_password":"new-password"}`, pair.AccessToken)
	if res.Code != http.StatusNoContent {
		t.Fatalf("change status = %d, want %d; body = %s", res.Code, http.StatusNoContent, res.Body.String())
	}

	res = doJSON(t, handler, http.MethodPost, "/auth/refresh",
		`{"refresh_token":"`+pair.RefreshToken+`"}`, "")
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("refresh status = %d, want %d; body = %s", res.Code, http.StatusUnauthorized, res.Body.String())
	}

	res = doJSON(t, handler, http.MethodPost, "/auth/login",
		`{"identifier":"pwdtest","password":"old-password"}`, "")
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("old login status = %d, want %d; body = %s", res.Code, http.StatusUnauthorized, res.Body.String())
	}

	res = doJSON(t, handler, http.MethodPost, "/auth/login",
		`{"identifier":"pwdtest","password":"new-password"}`, "")
	if res.Code != http.StatusOK {
		t.Fatalf("new login status = %d, want %d; body = %s", res.Code, http.StatusOK, res.Body.String())
	}

	res = doJSON(t, handler, http.MethodPut, "/users/password",
		`{"current_password":"wrong","new_password":"another"}`, pair.AccessToken)
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("wrong current status = %d, want %d; body = %s", res.Code, http.StatusUnauthorized, res.Body.String())
	}

	res = doJSON(t, handler, http.MethodPut, "/users/password",
		`{"current_password":"new-password","new_password":"new-password"}`, "")
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("missing token status = %d, want %d; body = %s", res.Code, http.StatusUnauthorized, res.Body.String())
	}
}

// TestAppNewsRouteIsServed proves the news route rides the production graph.
// With memory stores the list starts empty, so the endpoint answers an empty
// page. Every row on the wire must carry the source and group keys.
func TestAppNewsRouteIsServed(t *testing.T) {
	handler := newTestApp(t).Handler()

	res := doJSON(t, handler, http.MethodGet, "/news", "", "")
	if res.Code != http.StatusOK {
		t.Fatalf("news status = %d, want %d; body = %s", res.Code, http.StatusOK, res.Body.String())
	}
	var page struct {
		Data []map[string]json.RawMessage `json:"data"`
		Meta struct {
			Total int `json:"total"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode news body: %v", err)
	}
	for index, row := range page.Data {
		if _, ok := row["source"]; !ok {
			t.Fatalf("news row %d misses the source key: %v", index, row)
		}
		if _, ok := row["group"]; !ok {
			t.Fatalf("news row %d misses the group key: %v", index, row)
		}
	}

	res = doJSON(t, handler, http.MethodGet, "/news/sources", "", "")
	if res.Code != http.StatusOK {
		t.Fatalf("news sources status = %d, want %d; body = %s", res.Code, http.StatusOK, res.Body.String())
	}
}

// TestAppToolsRoutesAreServed proves the tools routes ride the production
// graph. With an empty snapshot the list answers an empty page and the static
// category mapping still answers with count 0.
func TestAppToolsRoutesAreServed(t *testing.T) {
	handler := newTestApp(t).Handler()

	res := doJSON(t, handler, http.MethodGet, "/tools", "", "")
	if res.Code != http.StatusOK {
		t.Fatalf("tools status = %d, want %d; body = %s", res.Code, http.StatusOK, res.Body.String())
	}
	var page struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
		Meta struct {
			Page       int `json:"page"`
			PerPage    int `json:"per_page"`
			Total      int `json:"total"`
			TotalPages int `json:"total_pages"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode tools list: %v", err)
	}
	if len(page.Data) != 0 || page.Meta.Total != 0 || page.Meta.Page != 1 {
		t.Fatalf("tools body = %s, want page 1 of an empty catalog", res.Body.String())
	}

	res = doJSON(t, handler, http.MethodGet, "/tools/categories", "", "")
	if res.Code != http.StatusOK {
		t.Fatalf("tools categories status = %d, want %d; body = %s", res.Code, http.StatusOK, res.Body.String())
	}
	var cats []struct {
		Slug  string `json:"slug"`
		Count int    `json:"count"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &cats); err != nil {
		t.Fatalf("decode tools categories: %v", err)
	}
	if len(cats) != 3 || cats[0].Slug != "providers" || cats[0].Count != 0 {
		t.Fatalf("tools categories = %+v, want 3 rows with count 0", cats)
	}
}

func TestAppToolsSyncUsesConfiguredSource(t *testing.T) {
	cfg := config.Config{
		Service:           "sweg-ai-test",
		Env:               "test",
		Version:           "test",
		JWTSecret:         "test-secret-for-app-tests",
		JWTAccessTTL:      24 * time.Hour,
		JWTRefreshTTL:     24 * time.Hour,
		ToolsSource:       "../tools/testdata",
		ToolsSyncInterval: time.Hour,
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	a := New(cfg, log, nil)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.RunToolsSync(ctx)
	}()

	deadline := time.Now().Add(2 * time.Second)
	var total int
	for time.Now().Before(deadline) {
		res := doJSON(t, a.Handler(), http.MethodGet, "/tools", "", "")
		if res.Code == http.StatusOK {
			var page struct {
				Meta struct {
					Total int `json:"total"`
				} `json:"meta"`
			}
			if err := json.Unmarshal(res.Body.Bytes(), &page); err == nil && page.Meta.Total > 0 {
				total = page.Meta.Total
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}

	cancel()
	<-done

	if total == 0 {
		t.Fatal("RunToolsSync did not populate tools from ToolsSource")
	}
}

// TestAppWantedRoutesAreServed proves the wanted routes ride the production
// graph. With memory stores the list starts empty, so the endpoint answers [].
func TestAppWantedRoutesAreServed(t *testing.T) {
	handler := newTestApp(t).Handler()

	res := doJSON(t, handler, http.MethodGet, "/wanted", "", "")
	if res.Code != http.StatusOK {
		t.Fatalf("wanted status = %d, want %d; body = %s", res.Code, http.StatusOK, res.Body.String())
	}
	if body := strings.TrimSpace(res.Body.String()); body != "[]" {
		t.Fatalf("wanted body = %q, want an empty list", body)
	}

	res = doJSON(t, handler, http.MethodPost, "/wanted", `{"slug":"missing-post"}`, "")
	if res.Code != http.StatusNotFound {
		t.Fatalf("wanted add missing status = %d, want %d; body = %s", res.Code, http.StatusNotFound, res.Body.String())
	}
}

// TestAppCORSAllowlist proves preflights answer only for configured origins.
// The static frontend lives on another host, so the browser sends OPTIONS
// first; unlisted origins fall through to the mux untouched.
func TestAppCORSAllowlist(t *testing.T) {
	cfg := config.Config{
		Service:       "sweg-ai-test",
		Env:           "test",
		Version:       "test",
		JWTSecret:     "test-secret-for-app-tests",
		JWTAccessTTL:  24 * time.Hour,
		JWTRefreshTTL: 24 * time.Hour,
		CORSOrigins:   []string{"https://ai.swegrowth.id"},
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := New(cfg, log, nil).Handler()

	preflight := httptest.NewRequest(http.MethodOptions, "/users/register", nil)
	preflight.Header.Set("Origin", "https://ai.swegrowth.id")
	preflight.Header.Set("Access-Control-Request-Method", http.MethodPost)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, preflight)
	if res.Code != http.StatusNoContent {
		t.Fatalf("preflight status = %d, want %d", res.Code, http.StatusNoContent)
	}
	if got := res.Header().Get("Access-Control-Allow-Origin"); got != "https://ai.swegrowth.id" {
		t.Fatalf("preflight allow-origin = %q, want the frontend origin", got)
	}
	if res.Header().Get("Access-Control-Allow-Headers") == "" {
		t.Fatal("preflight missed allow-headers")
	}

	res = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/categories", nil)
	req.Header.Set("Origin", "https://ai.swegrowth.id")
	handler.ServeHTTP(res, req)
	if got := res.Header().Get("Access-Control-Allow-Origin"); got != "https://ai.swegrowth.id" {
		t.Fatalf("GET allow-origin = %q, want the frontend origin", got)
	}

	res = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodOptions, "/users/register", nil)
	req.Header.Set("Origin", "https://evil.example")
	handler.ServeHTTP(res, req)
	if res.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("unlisted origin received allow-origin")
	}
	if res.Code != http.StatusMethodNotAllowed {
		t.Fatalf("unlisted preflight status = %d, want %d", res.Code, http.StatusMethodNotAllowed)
	}
}

func TestAppMagicLinkEndToEndWithLogMailer(t *testing.T) {
	var logBuf bytes.Buffer
	cfg := config.Config{
		Service:          "sweg-ai-test",
		Env:              "test",
		Version:          "test",
		JWTSecret:        "test-secret-for-app-tests",
		JWTAccessTTL:     24 * time.Hour,
		JWTRefreshTTL:    24 * time.Hour,
		MagicLinkTTL:     15 * time.Minute,
		MagicLinkBaseURL: "https://ai.swegrowth.id/login/magic",
	}
	log := slog.New(slog.NewTextHandler(&logBuf, nil))
	handler := New(cfg, log, nil).Handler()

	res := doJSON(t, handler, http.MethodPost, "/users/register",
		`{"username":"magicuser","email":"magic@test.id","password":"password"}`, "")
	if res.Code != http.StatusCreated {
		t.Fatalf("register status = %d, want %d; body = %s", res.Code, http.StatusCreated, res.Body.String())
	}

	res = doJSON(t, handler, http.MethodPost, "/auth/magic-link", `{"email":"magic@test.id"}`, "")
	if res.Code != http.StatusOK {
		t.Fatalf("magic-link status = %d, want 200; body = %s", res.Code, res.Body.String())
	}

	logged := logBuf.String()
	const prefix = "https://ai.swegrowth.id/login/magic?token="
	idx := strings.Index(logged, prefix)
	if idx < 0 {
		t.Fatalf("log output missing magic link prefix %q: %s", prefix, logged)
	}
	rest := logged[idx:]
	end := strings.IndexAny(rest, "\\\n\" ")
	if end > 0 {
		rest = rest[:end]
	}
	parsedURL, err := url.Parse(rest)
	if err != nil {
		t.Fatalf("parse logged URL %q: %v", rest, err)
	}
	rawToken := parsedURL.Query().Get("token")
	if len(rawToken) != 43 {
		t.Fatalf("token length = %d, want 43; url = %q", len(rawToken), rest)
	}

	verifyRes := doJSON(t, handler, http.MethodPost, "/auth/magic-link/verify", `{"token":"`+rawToken+`"}`, "")
	if verifyRes.Code != http.StatusOK {
		t.Fatalf("verify status = %d, want 200; body = %s", verifyRes.Code, verifyRes.Body.String())
	}
	var pair auth.Pair
	if err := json.Unmarshal(verifyRes.Body.Bytes(), &pair); err != nil {
		t.Fatalf("decode verify response: %v", err)
	}
	if pair.AccessToken == "" {
		t.Fatal("verify response misses access_token")
	}

	usersRes := doJSON(t, handler, http.MethodGet, "/users", "", pair.AccessToken)
	if usersRes.Code != http.StatusOK {
		t.Fatalf("GET /users status = %d, want 200", usersRes.Code)
	}

	reuseRes := doJSON(t, handler, http.MethodPost, "/auth/magic-link/verify", `{"token":"`+rawToken+`"}`, "")
	if reuseRes.Code != http.StatusUnauthorized {
		t.Fatalf("second verify status = %d, want 401", reuseRes.Code)
	}
}

func TestAppPanicsWhenMailConfigMissing(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	validConfig := func() config.Config {
		return config.Config{
			Env:              "prod",
			JWTSecret:        "prod-secret",
			JWTAccessTTL:     time.Hour,
			JWTRefreshTTL:    time.Hour,
			MagicLinkBaseURL: "https://ai.swegrowth.id/login/magic",
			SMTPHost:         "smtp.sumopod.com",
			SMTPPort:         "465",
			SMTPUsername:     "user@sumopod.test",
			SMTPPassword:     "secret",
			MailFrom:         "SWEG-AI <noreply@ai-sweg.my.id>",
		}
	}
	for name, tc := range map[string]struct {
		mutate    func(*config.Config)
		wantPanic string
	}{
		"missing_smtp_host": {
			mutate:    func(c *config.Config) { c.SMTPHost = "" },
			wantPanic: "app: empty SMTP_HOST in prod",
		},
		"missing_base_url": {
			mutate:    func(c *config.Config) { c.MagicLinkBaseURL = "" },
			wantPanic: "app: empty MAGIC_LINK_BASE_URL in prod",
		},
		"missing_mail_from": {
			mutate:    func(c *config.Config) { c.MailFrom = "" },
			wantPanic: "mailer: empty MAIL_FROM",
		},
		"dev_missing_smtp_username": {
			mutate: func(c *config.Config) {
				c.Env = "dev"
				c.SMTPUsername = ""
			},
			wantPanic: "mailer: empty SMTP_USERNAME",
		},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := validConfig()
			tc.mutate(&cfg)
			defer func() {
				got := recover()
				if got == nil {
					t.Fatalf("expected New() to panic for %s", name)
				}
				msg, ok := got.(string)
				if !ok || !strings.Contains(msg, tc.wantPanic) {
					t.Fatalf("panic = %v, want message containing %q", got, tc.wantPanic)
				}
			}()
			_ = New(cfg, log, nil)
		})
	}
}

// TestAppBootWithSMTPConfigDoesNotDial proves New only validates SMTP settings.
// The real SMTP mailer is wired, but boot must not open a connection.
func TestAppBootWithSMTPConfigDoesNotDial(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() { _ = ln.Close() }()
	host, port, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatalf("split listener address: %v", err)
	}

	cfg := config.Config{
		Service:          "sweg-ai-test",
		Env:              "dev",
		Version:          "test",
		JWTSecret:        "test-secret-for-app-tests",
		JWTAccessTTL:     24 * time.Hour,
		JWTRefreshTTL:    24 * time.Hour,
		MagicLinkTTL:     15 * time.Minute,
		MagicLinkBaseURL: "https://ai.swegrowth.id/login/magic",
		SMTPHost:         host,
		SMTPPort:         port,
		SMTPUsername:     "user@sumopod.test",
		SMTPPassword:     "secret",
		MailFrom:         "SWEG-AI <noreply@ai-sweg.my.id>",
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	_ = New(cfg, log, nil)

	if tcpLn, ok := ln.(*net.TCPListener); ok {
		_ = tcpLn.SetDeadline(time.Now().Add(100 * time.Millisecond))
	}
	conn, err := ln.Accept()
	if err == nil {
		_ = conn.Close()
		t.Fatal("app.New opened an SMTP connection at boot")
	}
}
