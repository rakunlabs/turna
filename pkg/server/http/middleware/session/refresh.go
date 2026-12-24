package session

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/rakunlabs/turna/pkg/server/http/httputil"
	"github.com/rakunlabs/turna/pkg/server/http/middleware/oauth2/claims"
	"github.com/rakunlabs/turna/pkg/server/http/middleware/session/request"
	"github.com/rakunlabs/turna/pkg/server/http/middleware/session/store"
)

// refreshTimeout bounds a token refresh including storing its result.
const refreshTimeout = 30 * time.Second

var (
	// errSessionUnavailable marks failures that say nothing about the session
	// itself: the token endpoint or the session store could not be reached.
	// The session is kept and the request can be retried.
	errSessionUnavailable = errors.New("session temporarily unavailable")

	errProviderNotFound = errors.New("provider not found")
)

// IsUnavailable reports whether err is a transient session failure. Callers
// must not delete the session for such errors; it is shared by every app
// validating against the same store and is likely still valid.
func IsUnavailable(err error) bool {
	return errors.Is(err, errSessionUnavailable) || errors.Is(err, store.ErrUnavailable)
}

// refreshRejected reports whether the token endpoint definitively refused the
// refresh token (invalid_grant, revoked, expired session).
func refreshRejected(err error) bool {
	if errors.Is(err, errProviderNotFound) {
		return true
	}

	var statusErr *request.StatusError
	if errors.As(err, &statusErr) {
		switch statusErr.StatusCode {
		case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden:
			return true
		}
	}

	return false
}

// refreshSession refreshes the access token and stores the result. A failed
// refresh is only final when the provider rejected the token; when another
// request, replica or app sharing the session refreshed it in the meantime
// the stored token is used instead.
func (m *Session) refreshSession(w http.ResponseWriter, r *http.Request, providerName string, token *TokenData) (*TokenData, error) {
	// The refresh is shared with concurrent requests and may consume a
	// single-use refresh token, so a client that goes away must not abort it.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), refreshTimeout)
	defer cancel()
	r = r.WithContext(ctx)

	refreshData, err := m.refreshTokenData(r, providerName, token)
	if err != nil {
		if current, ok := m.rotatedToken(r, token); ok {
			return current, nil
		}

		if refreshRejected(err) {
			return nil, err
		}

		return nil, errors.Join(errSessionUnavailable, err)
	}

	refreshData, err = keepOmittedFields(refreshData, token)
	if err != nil {
		return nil, err
	}

	refreshed, err := ParseToken(refreshData)
	if err != nil {
		return nil, err
	}

	if err := m.SetToken(w, r, refreshData, providerName); err != nil {
		// the new access token is valid, so serve this request; the stored
		// session keeps the previous token and refreshes again next time
		slog.Warn("cannot store refreshed session", "error", err.Error())
	}

	return refreshed, nil
}

// keepOmittedFields carries values over that a refresh response may leave out
// because they did not change: the refresh token and scope (RFC 6749 §5.1, §6)
// and the id_token (OIDC Core §12.2), which logout needs.
func keepOmittedFields(refreshData []byte, previous *TokenData) ([]byte, error) {
	refreshed, err := ParseToken(refreshData)
	if err != nil {
		return nil, err
	}

	keep := map[string]string{}
	if refreshed.RefreshToken == "" && previous.RefreshToken != "" {
		keep["refresh_token"] = previous.RefreshToken
	}
	if refreshed.Scope == "" && previous.Scope != "" {
		keep["scope"] = previous.Scope
	}
	if refreshed.IDToken == "" && previous.IDToken != "" {
		keep["id_token"] = previous.IDToken
	}
	if len(keep) == 0 {
		return refreshData, nil
	}

	fields := map[string]json.RawMessage{}
	if err := json.Unmarshal(refreshData, &fields); err != nil {
		return nil, err
	}
	for k, v := range keep {
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		fields[k] = raw
	}

	return json.Marshal(fields)
}

// validateSession refreshes the stored token when needed and validates it. It
// returns the claims, the effective provider and the token in use.
//
// A token signed by an unknown key is not proof of an invalid session: the
// provider may have rotated its keys. The provider decides by accepting or
// rejecting a refresh; if it accepts but its keys are still unknown here, the
// key set lags behind and the session is kept.
func (m *Session) validateSession(w http.ResponseWriter, r *http.Request, providerName string, token *TokenData) (*claims.Custom, string, *TokenData, error) {
	refreshed := false
	if !m.Action.Token.DisableRefresh {
		need, err := IsRefreshNeed(token.AccessToken)
		if err != nil {
			return nil, "", nil, err
		}

		if need {
			token, err = m.refreshSession(w, r, providerName, token)
			if err != nil {
				return nil, "", nil, err
			}
			refreshed = true
		}
	}

	customClaims, validatedProvider, err := m.ValidateAccessToken(r.Context(), token.AccessToken)

	if unknownKey(err) && !refreshed && !m.Action.Token.DisableRefresh && token.RefreshToken != "" {
		token, err = m.refreshSession(w, r, providerName, token)
		if err != nil {
			return nil, "", nil, err
		}
		refreshed = true

		customClaims, validatedProvider, err = m.ValidateAccessToken(r.Context(), token.AccessToken)
	}

	if err != nil {
		if refreshed && unknownKey(err) {
			err = errors.Join(errSessionUnavailable, err)
		}

		return nil, "", nil, err
	}

	return customClaims, validatedProvider, token, nil
}

// unknownKey reports a token whose signing key is not in the loaded key sets.
func unknownKey(err error) bool {
	return errors.Is(err, ErrKIDNotFound) && !IsUnavailable(err)
}

// rotatedToken re-reads the session and returns its token when it differs
// from the one that failed to refresh and does not need a refresh itself.
func (m *Session) rotatedToken(r *http.Request, token *TokenData) (*TokenData, bool) {
	v, err := m.store.Get(r, m.GetCookieName(r))
	if err != nil || v.IsNew {
		return nil, false
	}

	token64, _ := v.Values[TokenKey].(string)
	current, err := ParseToken64(token64)
	if err != nil || current.AccessToken == "" || current.AccessToken == token.AccessToken {
		return nil, false
	}

	if need, err := IsRefreshNeed(current.AccessToken); err != nil || need {
		return nil, false
	}

	return current, true
}

// sessionUnavailable answers a transient failure without touching the
// session cookie, so the client can simply retry.
func (m *Session) sessionUnavailable(w http.ResponseWriter, err error) {
	slog.Warn("session temporarily unavailable", "error", err.Error())

	w.Header().Set("Retry-After", "1")
	httputil.JSON(w, http.StatusServiceUnavailable, MetaData{Error: http.StatusText(http.StatusServiceUnavailable)})
}
