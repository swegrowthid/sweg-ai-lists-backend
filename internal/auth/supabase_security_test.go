package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/swegrowthid/sweg-ai-lists-backend/internal/user"
)

func TestNewSupabaseRejectsPlainHTTPRemote(t *testing.T) {
	defer func() {
		recovered := recover()
		if recovered == nil {
			t.Fatal("NewSupabase() did not panic")
		}
		if !strings.Contains(fmt.Sprint(recovered), "https") {
			t.Fatalf("panic = %v, want https error", recovered)
		}
	}()
	users := user.NewService(user.NewMemoryStore())
	tokens := NewTokens(testSecret, time.Hour, time.Hour)
	NewSupabase("http://example.supabase.co", testSupabaseKey, users, tokens, NewMemoryRefreshStore())
}

func TestNewSupabaseAcceptsHTTPS(t *testing.T) {
	users := user.NewService(user.NewMemoryStore())
	tokens := NewTokens(testSecret, time.Hour, time.Hour)
	client := NewSupabase("https://example.supabase.co/", testSupabaseKey, users, tokens, NewMemoryRefreshStore())
	if client.baseURL != "https://example.supabase.co" {
		t.Fatalf("baseURL = %q, want trimmed https URL", client.baseURL)
	}
}

func TestSupabaseDoesNotFollowRedirects(t *testing.T) {
	var targetHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits.Add(1)
		_, _ = w.Write([]byte(`{"id":"id","email":"a@example.com","email_confirmed_at":"2026-11-01T00:00:00Z"}`))
	}))
	t.Cleanup(target.Close)

	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/auth/v1/user", http.StatusFound)
	}))
	t.Cleanup(redirector.Close)

	users := user.NewService(user.NewMemoryStore())
	tokens := NewTokens(testSecret, time.Hour, time.Hour)
	client := NewSupabase(redirector.URL, testSupabaseKey, users, tokens, NewMemoryRefreshStore())
	_, err := client.fetchUser(context.Background(), "token")
	if !errors.Is(err, ErrSupabaseUnavailable) {
		t.Fatalf("fetchUser() error = %v, want ErrSupabaseUnavailable", err)
	}
	if targetHits.Load() != 0 {
		t.Fatalf("redirect target hits = %d, want 0", targetHits.Load())
	}
}
