package auth

import (
	"context"
	"database/sql"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/rakunlabs/turna/pkg/server/http/middleware/auth/data"
)

func TestPasswordAttemptAliasKey(t *testing.T) {
	if a, b := passwordAttemptAliasKey("John  Doe"), passwordAttemptAliasKey(" john doe"); a != b {
		t.Fatalf("%q != %q", a, b)
	}
	if passwordAttemptAliasKey("x") == passwordAttemptUserKey("x") {
		t.Fatal("alias and user id must not share a count")
	}
}

// TestPasswordThrottleIntegration runs against a real PostgreSQL when
// AUTH_TEST_DSN is set.
func TestPasswordThrottleIntegration(t *testing.T) {
	dsn := os.Getenv("AUTH_TEST_DSN")
	if dsn == "" {
		t.Skip("AUTH_TEST_DSN is not set")
	}

	ctx := context.Background()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := migrate(ctx, db, Migration{}); err != nil {
		t.Fatal(err)
	}
	cipher, err := NewCipher("integration-test-key")
	if err != nil {
		t.Fatal(err)
	}
	s := NewStore(db, cipher)
	suffix := time.Now().Format("150405.000000000")

	reserve := func(key string) time.Duration {
		t.Helper()
		wait, err := s.ReservePasswordAttempt(ctx, key)
		if err != nil {
			t.Fatal(err)
		}

		return wait
	}
	expire := func(key string) {
		t.Helper()
		if _, err := db.ExecContext(ctx, `UPDATE auth_password_attempts SET locked_until = now() WHERE id = $1`, key); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("waits grow up to the maximum", func(t *testing.T) {
		key := "grow-" + suffix
		for i := range passwordFreeAttempts {
			if wait := reserve(key); wait != 0 {
				t.Fatalf("attempt %d waits %v", i+1, wait)
			}
		}
		for _, want := range []time.Duration{10, 20, 40, 80, 160, 300, 300} {
			want *= time.Second
			for range 2 { // refused attempts must not extend the wait
				if wait := reserve(key); wait > want || wait < want-2*time.Second {
					t.Fatalf("wait = %v, want %v", wait, want)
				}
			}
			expire(key)
			if wait := reserve(key); wait != 0 {
				t.Fatalf("still waiting %v", wait)
			}
		}

		if _, err := db.ExecContext(ctx, `UPDATE auth_password_attempts SET locked_until = now(), updated_at = now() - interval '2 hours' WHERE id = $1`, key); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if wait := reserve(key); wait != 0 {
				t.Fatalf("count did not start over: %v", wait)
			}
		}
	})

	t.Run("parallel attempts share the limit", func(t *testing.T) {
		var allowed atomic.Int32
		var wg sync.WaitGroup
		for range 40 {
			wg.Go(func() {
				if wait, err := s.ReservePasswordAttempt(ctx, "parallel-"+suffix); err == nil && wait == 0 {
					allowed.Add(1)
				}
			})
		}
		wg.Wait()
		if got := allowed.Load(); got != passwordFreeAttempts {
			t.Fatalf("allowed = %d", got)
		}
	})

	t.Run("returned attempts do not count", func(t *testing.T) {
		key := "returned-" + suffix
		for range 3 * passwordFreeAttempts {
			if wait := reserve(key); wait != 0 {
				t.Fatalf("wait = %v", wait)
			}
			if err := s.ReturnPasswordAttempt(ctx, key); err != nil {
				t.Fatal(err)
			}
		}
	})

	t.Run("password grant", func(t *testing.T) {
		hash, err := bcrypt.GenerateFromPassword([]byte("right"), bcrypt.MinCost)
		if err != nil {
			t.Fatal(err)
		}
		id := "throttled-" + suffix
		sn := testJWTSnapshot(t)
		sn.TOTP.Disabled = true
		sn.Users = map[string]*data.User{id: {ID: id, Alias: []string{"a", "b"}, Local: true, Details: map[string]any{"password": base64.StdEncoding.EncodeToString(hash)}}}
		sn.Alias = map[string]string{"a": id, "b": id}
		sn.OAuthClients = map[string]AccessClient{"ui": {ClientSecret: "s"}}
		cache := NewCache(nil)
		cache.snap.Store(sn)
		m := &Auth{PrefixPath: "/auth", cache: cache, store: s}

		login := func(username, password string) *httptest.ResponseRecorder {
			form := url.Values{"grant_type": {"password"}, "client_id": {"ui"}, "client_secret": {"s"}, "username": {username}, "password": {password}}
			r := httptest.NewRequest(http.MethodPost, "/auth/oauth2/token", strings.NewReader(form.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			rec := httptest.NewRecorder()
			m.APIToken(rec, r)

			return rec
		}

		// a correct password clears the count
		for range 2 {
			for i := range passwordFreeAttempts - 1 {
				if rec := login([]string{"a", "b"}[i%2], "wrong"); rec.Code != http.StatusBadRequest {
					t.Fatalf("status = %d", rec.Code)
				}
			}
			if rec := login("a", "right"); rec.Code != http.StatusOK {
				t.Fatalf("status = %d %s", rec.Code, rec.Body)
			}
		}

		for i := range passwordFreeAttempts {
			login([]string{"a", "b"}[i%2], "wrong")
		}
		rec := login("a", "right")
		if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
			t.Fatalf("status = %d headers = %v", rec.Code, rec.Header())
		}

		expire(passwordAttemptUserKey(id))
		if rec := login("a", "right"); rec.Code != http.StatusOK {
			t.Fatalf("after the wait: %d %s", rec.Code, rec.Body)
		}
	})

	t.Run("password change clears the count", func(t *testing.T) {
		id, err := s.CreateUser(ctx, data.User{Alias: []string{"throttle-" + suffix}, Local: true, Details: map[string]any{"password": "first-password"}})
		if err != nil {
			t.Fatal(err)
		}
		defer s.DeleteUser(ctx, id) //nolint:errcheck

		key := passwordAttemptUserKey(id)
		for range passwordFreeAttempts {
			reserve(key)
		}
		if err := s.UpdateUserPassword(ctx, id, "second-password"); err != nil {
			t.Fatal(err)
		}
		if wait := reserve(key); wait != 0 {
			t.Fatalf("wait = %v", wait)
		}
	})
}
