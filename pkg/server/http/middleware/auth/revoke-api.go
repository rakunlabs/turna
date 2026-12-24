package auth

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/rakunlabs/turna/pkg/server/http/httputil"
	"github.com/rakunlabs/turna/pkg/server/http/middleware/auth/data"
)

// revokedToken is the payload stored for a revoked token jti or session sid.
type revokedToken struct {
	Subject  string `json:"sub,omitempty"`
	ClientID string `json:"azp,omitempty"`
	Type     string `json:"typ,omitempty"`
}

// isTokenRevoked reports whether the jti is on the revocation list.
func (m *Auth) isTokenRevoked(ctx context.Context, jti string) bool {
	revoked, _ := m.revocationStatus(ctx, flowKindRevoked, jti)

	return revoked
}

func (m *Auth) revocationStatus(ctx context.Context, kind, id string) (bool, error) {
	if id == "" {
		return false, nil
	}

	var payload revokedToken
	err := m.store.GetFlowCode(ctx, kind, id, &payload)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, data.ErrNotFound) {
		return false, nil
	}

	return false, err
}

func (m *Auth) claimsRevoked(ctx context.Context, claims jwt.MapClaims) (bool, error) {
	if m.passwordChangedSince(claims) {
		return true, nil
	}

	jti, _ := claims["jti"].(string)
	sid, _ := claims["sid"].(string)
	revoked, err := m.revocationStatus(ctx, flowKindRevoked, jti)
	if err != nil || revoked {
		return revoked, err
	}

	return m.revocationStatus(ctx, flowKindRevokedSession, sid)
}

// AccessClaimsRevoked implements session.InfClaimsRevocationChecker.
func (m *Auth) AccessClaimsRevoked(ctx context.Context, claims map[string]any) (bool, error) {
	return m.claimsRevoked(ctx, claims)
}

// passwordChangedSince reports whether the user's password changed after the
// sign-in the token belongs to.
func (m *Auth) passwordChangedSince(claims jwt.MapClaims) bool {
	if m.cache == nil {
		return false
	}

	sub, _ := claims["sub"].(string)
	user := m.cache.Snapshot().Users[sub]
	if user == nil || user.PasswordChangedAt == 0 {
		return false
	}

	authTime := claimInt64(claims["auth_time"])
	if authTime == 0 {
		authTime = claimInt64(claims["iat"])
	}

	return authTime < user.PasswordChangedAt
}

func claimInt64(value any) int64 {
	switch v := value.(type) {
	case int:
		return int64(v)
	case int64:
		return v
	case float64:
		return int64(v)
	case json.Number:
		n, _ := v.Int64()

		return n
	default:
		return 0
	}
}

// TokenRevoked exposes the revocation list to other middlewares (e.g. the
// oauth2resource middleware) through the issuer registry.
func (m *Auth) TokenRevoked(ctx context.Context, jti string) bool {
	return m.isTokenRevoked(ctx, jti)
}

// refreshUse records the first time a rotating refresh token was redeemed.
type refreshUse struct {
	UsedAt int64 `json:"used_at"`
}

// refreshReused marks the refresh token jti as used and reports whether it
// had already been used before the grace window. Within the window the token
// stays usable, so parallel tabs, replicas and apps sharing one session can
// race a refresh. Outside it the token is treated as leaked: the whole session
// family is revoked.
func (m *Auth) refreshReused(ctx context.Context, claims jwt.MapClaims, jti, sid string, expiresAt time.Time, grace time.Duration) (bool, error) {
	ttl := time.Until(expiresAt)
	if ttl <= 0 {
		return false, nil
	}

	now := time.Now()
	created, err := m.store.CreateFlowCodeOnce(ctx, flowKindRefreshUsed, jti, refreshUse{UsedAt: now.Unix()}, ttl)
	if err != nil || created {
		return false, err
	}

	var use refreshUse
	if err := m.store.GetFlowCode(ctx, flowKindRefreshUsed, jti, &use); err != nil {
		if errors.Is(err, data.ErrNotFound) {
			return false, nil
		}

		return false, err
	}

	if now.Sub(time.Unix(use.UsedAt, 0)) <= grace {
		return false, nil
	}

	sub, _ := claims["sub"].(string)
	azp, _ := claims["azp"].(string)
	payload := revokedToken{Subject: sub, ClientID: azp, Type: "Refresh"}

	sessionTTL := ttl
	if sessionExp := claimInt64(claims["session_exp"]); sessionExp > 0 {
		sessionTTL = max(sessionTTL, time.Until(time.Unix(sessionExp, 0)))
	}

	if _, err := m.store.CreateFlowCodeOnce(ctx, flowKindRevokedSession, sid, payload, sessionTTL); err != nil {
		return false, err
	}

	slog.Warn("refresh token reuse detected, session revoked", "sub", sub, "azp", azp, "sid", sid)
	m.audit(nil, AuditEvent{Event: auditRefreshReuse, Outcome: auditFailure, Subject: sub, ClientID: azp, Detail: map[string]any{"sid": sid}})

	return true, nil
}

// TokenClaimsRevoked checks both a token and its session family. Resource
// middleware uses the error to fail closed when PostgreSQL is unavailable.
func (m *Auth) TokenClaimsRevoked(ctx context.Context, jti, sid string) (bool, error) {
	revoked, err := m.revocationStatus(ctx, flowKindRevoked, jti)
	if err != nil || revoked {
		return revoked, err
	}

	return m.revocationStatus(ctx, flowKindRevokedSession, sid)
}

// revokeRawToken parses a token issued by this middleware. Access tokens put
// their jti on the denylist; refresh tokens revoke the complete sid family.
// Invalid or already expired tokens are a no-op (RFC 7009 semantics).
// A non-empty clientID restricts revocation to tokens issued to that client
// (RFC 7009 §2.1); tokens of other clients are silently left alone.
func (m *Auth) revokeRawToken(ctx context.Context, token, clientID string) error {
	signer, err := m.jwtRuntime(ctx)
	if err != nil {
		return err
	}

	claims := jwt.MapClaims{}
	if _, err := signer.Parse(token, &claims); err != nil {
		return nil //nolint:nilerr // foreign/expired tokens need no revocation
	}

	jti, _ := claims["jti"].(string)
	sid, _ := claims["sid"].(string)
	typ, _ := claims["typ"].(string)
	exp := claimInt64(claims["exp"])
	if jti == "" || exp <= 0 {
		return nil
	}

	if clientID != "" {
		if owner := tokenClientID(claims); owner != "" && owner != clientID {
			return nil
		}
	}

	kind := flowKindRevoked
	id := jti
	if typ == "Refresh" {
		if sid == "" {
			sid = jti
		}
		kind = flowKindRevokedSession
		id = sid
		if sessionExp := claimInt64(claims["session_exp"]); sessionExp > exp {
			exp = sessionExp
		}
	}

	ttl := time.Until(time.Unix(exp, 0))
	if ttl <= 0 {
		return nil
	}

	sub, _ := claims["sub"].(string)
	azp, _ := claims["azp"].(string)

	payload := revokedToken{
		Subject:  sub,
		ClientID: azp,
		Type:     typ,
	}
	_, err = m.store.CreateFlowCodeOnce(ctx, kind, id, payload, ttl)
	if err != nil {
		return err
	}

	// Keep rolling upgrades safe: older replicas only know the per-JTI list.
	if kind == flowKindRevokedSession {
		_, err = m.store.CreateFlowCodeOnce(ctx, flowKindRevoked, jti, payload, ttl)
	}

	return err
}

// RevokeToken implements session.InfRevoker so the login middleware can
// revoke session tokens on logout.
func (m *Auth) RevokeToken(ctx context.Context, token string) error {
	return m.revokeRawToken(ctx, token, "")
}

func tokenClientID(claims jwt.MapClaims) string {
	if azp, _ := claims["azp"].(string); azp != "" {
		return azp
	}

	clientID, _ := claims["client_id"].(string)

	return clientID
}

// revokeRequest is the RFC 7009 form payload; client credentials may come
// from the body or basic auth.
type revokeRequest struct {
	Token         string `form:"token"           json:"token"`
	TokenTypeHint string `form:"token_type_hint" json:"token_type_hint"`
	ClientID      string `form:"client_id"       json:"client_id"`
	ClientSecret  string `form:"client_secret"   json:"client_secret"`
}

// APIRevoke implements RFC 7009 token revocation. Tokens are stateless JWTs,
// so revocation stores the jti on a denylist until the token expires; the
// refresh grant, token exchange and introspection honor that list.
func (m *Auth) APIRevoke(w http.ResponseWriter, r *http.Request) {
	req := revokeRequest{}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.HandleError(w, AccessTokenErrorResponse{
			Error:            "invalid_request",
			ErrorDescription: err.Error(),
			code:             http.StatusBadRequest,
		})

		return
	}

	clientID, clientSecret := req.ClientID, req.ClientSecret
	if id, secret, ok := r.BasicAuth(); ok {
		clientID, clientSecret = m.basicClientCredentials(id, secret)
	}

	if clientID == "" {
		httputil.HandleError(w, AccessTokenErrorResponse{
			Error:            "invalid_client",
			ErrorDescription: "client credentials not provided",
			code:             http.StatusUnauthorized,
		})

		return
	}

	if _, err := m.authorizationClient(r.Context(), clientID, clientSecret); err != nil {
		httputil.HandleError(w, AccessTokenErrorResponse{
			Error:            "invalid_client",
			ErrorDescription: err.Error(),
			code:             http.StatusUnauthorized,
		})

		return
	}
	if req.Token == "" {
		httputil.HandleError(w, AccessTokenErrorResponse{
			Error:            "invalid_request",
			ErrorDescription: "token is required",
			code:             http.StatusBadRequest,
		})

		return
	}

	// per RFC 7009 §2.2 an invalid or already expired token still returns 200
	if err := m.revokeRawToken(r.Context(), req.Token, clientID); err != nil {
		httputil.HandleError(w, AccessTokenErrorResponse{
			Error:            "server_error",
			ErrorDescription: err.Error(),
			code:             http.StatusInternalServerError,
		})

		return
	}

	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
}

// APIIntrospect implements RFC 7662 token introspection.
func (m *Auth) APIIntrospect(w http.ResponseWriter, r *http.Request) {
	req := revokeRequest{}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.HandleError(w, AccessTokenErrorResponse{
			Error:            "invalid_request",
			ErrorDescription: err.Error(),
			code:             http.StatusBadRequest,
		})

		return
	}

	clientID, clientSecret := req.ClientID, req.ClientSecret
	if id, secret, ok := r.BasicAuth(); ok {
		clientID, clientSecret = m.basicClientCredentials(id, secret)
	}

	if clientID == "" {
		httputil.HandleError(w, AccessTokenErrorResponse{
			Error:            "invalid_client",
			ErrorDescription: "client credentials not provided",
			code:             http.StatusUnauthorized,
		})

		return
	}

	if _, err := m.authorizationClient(r.Context(), clientID, clientSecret); err != nil {
		httputil.HandleError(w, AccessTokenErrorResponse{
			Error:            "invalid_client",
			ErrorDescription: err.Error(),
			code:             http.StatusUnauthorized,
		})

		return
	}

	w.Header().Set("Cache-Control", "no-store")

	inactive := map[string]any{"active": false}

	if req.Token == "" {
		httputil.JSON(w, http.StatusOK, inactive)

		return
	}

	signer, err := m.jwtRuntime(r.Context())
	if err != nil {
		httputil.HandleError(w, AccessTokenErrorResponse{
			Error:            "server_error",
			ErrorDescription: err.Error(),
			code:             http.StatusInternalServerError,
		})

		return
	}

	claims := jwt.MapClaims{}
	if err := m.parseOwnToken(signer, req.Token, &claims); err != nil {
		httputil.JSON(w, http.StatusOK, inactive)

		return
	}

	revoked, err := m.claimsRevoked(r.Context(), claims)
	if err != nil {
		httputil.HandleError(w, AccessTokenErrorResponse{
			Error:            "server_error",
			ErrorDescription: err.Error(),
			code:             http.StatusInternalServerError,
		})

		return
	}
	if revoked {
		httputil.JSON(w, http.StatusOK, inactive)

		return
	}
	sub, _ := claims["sub"].(string)
	typ, _ := claims["typ"].(string)
	user, userErr := m.cache.GetUser(data.GetUserRequest{ID: sub})
	if userErr != nil || user.Disabled || (typ != "Bearer" && typ != "Refresh") {
		httputil.JSON(w, http.StatusOK, inactive)
		return
	}

	response := map[string]any{
		"active":     true,
		"token_type": "Bearer",
		"iss":        m.issuerURL(r),
	}

	for _, key := range []string{"scope", "sub", "aud", "exp", "iat", "jti", "azp", "typ", "preferred_username", "email"} {
		if v, ok := claims[key]; ok {
			response[key] = v
		}
	}

	if azp, ok := claims["azp"].(string); ok {
		response["client_id"] = azp
	}

	if username, ok := claims["preferred_username"].(string); ok {
		response["username"] = username
	}

	httputil.JSON(w, http.StatusOK, response)
}
