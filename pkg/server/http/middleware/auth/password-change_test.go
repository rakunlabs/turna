package auth

import (
	"database/sql"
	"os"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/rakunlabs/turna/pkg/server/http/middleware/auth/data"
)

func TestPasswordChangedSince(t *testing.T) {
	cache := NewCache(nil)
	cache.snap.Store(&Snapshot{Users: map[string]*data.User{
		"changed": {ID: "changed", PasswordChangedAt: 1000},
		"never":   {ID: "never"},
	}})
	m := &Auth{cache: cache}

	for name, tt := range map[string]struct {
		claims jwt.MapClaims
		want   bool
	}{
		"signed in before":       {jwt.MapClaims{"sub": "changed", "auth_time": float64(999), "iat": float64(2000)}, true},
		"signed in after":        {jwt.MapClaims{"sub": "changed", "auth_time": float64(1000)}, false},
		"falls back to iat":      {jwt.MapClaims{"sub": "changed", "iat": float64(999)}, true},
		"password never changed": {jwt.MapClaims{"sub": "never", "auth_time": float64(1)}, false},
		"unknown user":           {jwt.MapClaims{"sub": "gone", "auth_time": float64(1)}, false},
	} {
		if got := m.passwordChangedSince(tt.claims); got != tt.want {
			t.Errorf("%s = %v, want %v", name, got, tt.want)
		}
	}
}

// TestPasswordChangeStampIntegration runs against a real PostgreSQL when
// AUTH_TEST_DSN is set.
func TestPasswordChangeStampIntegration(t *testing.T) {
	dsn := os.Getenv("AUTH_TEST_DSN")
	if dsn == "" {
		t.Skip("AUTH_TEST_DSN is not set")
	}

	ctx := t.Context()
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

	alias := "pwchange-" + time.Now().Format("150405.000000000")
	id, err := s.CreateUser(ctx, data.User{Alias: []string{alias}, Local: true, PasswordChangedAt: 5, Details: map[string]any{"password": "first-password"}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.DeleteUser(ctx, id) //nolint:errcheck

	read := func() *data.User {
		t.Helper()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback() //nolint:errcheck
		user, err := s.txUserByID(ctx, tx, id)
		if err != nil {
			t.Fatal(err)
		}

		return user
	}
	// reset puts a known old stamp so every step is observable
	reset := func() {
		t.Helper()
		if _, err := db.ExecContext(ctx, `UPDATE auth_users SET doc = jsonb_set(doc, '{password_changed_at}', '1') WHERE id = $1`, id); err != nil {
			t.Fatal(err)
		}
	}

	if got := read().PasswordChangedAt; got != 0 {
		t.Fatalf("new user stamp = %d", got)
	}

	description := "x"
	for name, tt := range map[string]struct {
		write   func() error
		changed bool
	}{
		"self service": {func() error { return s.UpdateUserPassword(ctx, id, "second-password") }, true},
		"patch": {func() error {
			return s.PatchUser(ctx, id, data.UserPatch{DetailsPatch: map[string]any{"password": "third-password"}})
		}, true},
		"put": {func() error {
			return s.PutUser(ctx, data.User{ID: id, Alias: []string{alias}, Local: true, Details: map[string]any{"password": "fourth-password"}})
		}, true},
		"other patch": {func() error { return s.PatchUser(ctx, id, data.UserPatch{Description: &description}) }, false},
		"other put": {func() error {
			return s.PutUser(ctx, data.User{ID: id, Alias: []string{alias}, Local: true, PasswordChangedAt: 77, Details: map[string]any{"name": "n"}})
		}, false},
	} {
		reset()
		if err := tt.write(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := read().PasswordChangedAt; (got != 1) != tt.changed || got == 77 {
			t.Errorf("%s: stamp = %d, want changed %v", name, got, tt.changed)
		}
	}
}
