package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/rakunlabs/turna/pkg/server/http/httputil"
)

const (
	// passwordFreeAttempts wrong passwords cause no wait except the last one.
	passwordFreeAttempts = 5
	// passwordFirstWait doubles with every further wrong password.
	passwordFirstWait = 10 * time.Second
	passwordMaxWait   = 5 * time.Minute
	// passwordAttemptReset without an attempt starts the count over.
	passwordAttemptReset = time.Hour
)

// passwordAttemptUserKey counts attempts of a known user, whichever alias was
// typed.
func passwordAttemptUserKey(userID string) string {
	return "user:" + userID
}

// passwordAttemptAliasKey counts attempts of a name only the directory knows.
// Directories ignore case and repeated spaces, so spellings share one count.
func passwordAttemptAliasKey(alias string) string {
	return "alias:" + strings.ToLower(strings.Join(strings.Fields(alias), " "))
}

// ReservePasswordAttempt counts an attempt before the password is checked, so
// parallel requests cannot pass the limit together. A positive wait means the
// attempt is refused; refused attempts are not counted and do not extend it.
func (s *Store) ReservePasswordAttempt(ctx context.Context, key string) (time.Duration, error) {
	const failures = `CASE WHEN a.updated_at < now() - $2 * interval '1 second' THEN 1 ELSE a.failures + 1 END`

	var count int
	err := s.db.QueryRowContext(ctx, `INSERT INTO auth_password_attempts AS a (id, failures) VALUES ($1, 1)
		ON CONFLICT (id) DO UPDATE SET
			failures = `+failures+`,
			locked_until = CASE WHEN `+failures+` >= $3::int
				THEN now() + LEAST($4 * power(2, LEAST(a.failures + 1 - $3::int, 20)), $5) * interval '1 second' END,
			updated_at = now()
		WHERE a.locked_until IS NULL OR a.locked_until <= now()
		RETURNING failures`,
		key, passwordAttemptReset.Seconds(), passwordFreeAttempts, passwordFirstWait.Seconds(), passwordMaxWait.Seconds(),
	).Scan(&count)
	if err == nil {
		return 0, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("reserve password attempt: %w", err)
	}

	var seconds float64
	err = s.db.QueryRowContext(ctx,
		`SELECT EXTRACT(EPOCH FROM locked_until - now())::float8 FROM auth_password_attempts WHERE id = $1 AND locked_until > now()`, key,
	).Scan(&seconds)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("read password attempts: %w", err)
	}

	// the wait may have ended between the statements
	return max(time.Duration(seconds*float64(time.Second)), time.Second), nil
}

// ClearPasswordAttempts forgets the attempts after a correct password.
func (s *Store) ClearPasswordAttempts(ctx context.Context, key string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM auth_password_attempts WHERE id = $1`, key)

	return err
}

// ReturnPasswordAttempt takes back an attempt whose password could not be
// checked, e.g. because the directory is down.
func (s *Store) ReturnPasswordAttempt(ctx context.Context, key string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE auth_password_attempts SET failures = GREATEST(failures - 1, 0), locked_until = NULL WHERE id = $1`, key)

	return err
}

// PrunePasswordAttempts removes counts that start over anyway.
func (s *Store) PrunePasswordAttempts(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM auth_password_attempts WHERE updated_at < now() - $1 * interval '1 second'`, passwordAttemptReset.Seconds())

	return err
}

func (m *Auth) reservePasswordAttempt(ctx context.Context, key string) (time.Duration, error) {
	if m.store == nil {
		return 0, nil
	}

	return m.store.ReservePasswordAttempt(ctx, key)
}

// allowPasswordAttempt reserves an attempt for the token endpoint; when it
// returns false the response has been written.
func (m *Auth) allowPasswordAttempt(w http.ResponseWriter, r *http.Request, key string) bool {
	wait, err := m.reservePasswordAttempt(r.Context(), key)
	if err != nil {
		slog.Error("auth: cannot count password attempt", "error", err.Error())
		httputil.HandleError(w, AccessTokenErrorResponse{Error: "server_error", ErrorDescription: "cannot check password attempts", code: http.StatusInternalServerError})

		return false
	}
	if wait > 0 {
		httputil.HandleError(w, AccessTokenErrorResponse{Error: "invalid_grant", ErrorDescription: setPasswordWait(w, wait), code: http.StatusTooManyRequests})

		return false
	}

	return true
}

// setPasswordWait sets Retry-After and returns the message for the user.
func setPasswordWait(w http.ResponseWriter, wait time.Duration) string {
	seconds := strconv.Itoa(int(math.Ceil(wait.Seconds())))
	w.Header().Set("Retry-After", seconds)

	return "too many failed attempts; try again in " + seconds + " seconds"
}

func (m *Auth) clearPasswordAttempts(ctx context.Context, key string) {
	if m.store == nil {
		return
	}
	if err := m.store.ClearPasswordAttempts(ctx, key); err != nil {
		slog.Warn("auth: cannot clear password attempts", "error", err.Error())
	}
}

func (m *Auth) returnPasswordAttempt(ctx context.Context, key string) {
	if m.store == nil {
		return
	}
	if err := m.store.ReturnPasswordAttempt(ctx, key); err != nil {
		slog.Warn("auth: cannot return password attempt", "error", err.Error())
	}
}
