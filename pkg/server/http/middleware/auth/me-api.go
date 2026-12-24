package auth

import (
	"net/http"

	"github.com/rakunlabs/turna/pkg/server/http/httputil"
	"github.com/rakunlabs/turna/pkg/server/http/middleware/auth/data"
)

// MeResponse is the self-service account overview for the X-User identity.
type MeResponse struct {
	ID          string         `json:"id"`
	Alias       []string       `json:"alias"`
	Details     map[string]any `json:"details"`
	Roles       []string       `json:"roles"`
	Permissions []string       `json:"permissions"`
	IsActive    bool           `json:"is_active"`
	// Local users manage their password here; non-local users authenticate
	// against LDAP or an upstream provider.
	Local bool `json:"local"`

	// security material overview
	TOTPEnabled  bool `json:"totp_enabled"`
	PasskeyCount int  `json:"passkey_count"`
	APIKeyCount  int  `json:"api_key_count"`

	// PasswordMinLength is what a password change is checked against.
	PasswordMinLength int `json:"password_min_length"`
}

// MeAPI returns the authenticated user's profile, roles, permissions and
// security material overview.
func (m *Auth) MeAPI(w http.ResponseWriter, r *http.Request) {
	user := m.xUserRequest(w, r, data.GetUserRequest{
		AddRoles:       true,
		AddPermissions: true,
		Sanitize:       true,
	})
	if user == nil {
		return
	}

	roles := make([]string, 0, len(user.Roles))
	for _, role := range user.Roles {
		roles = append(roles, role.Name)
	}

	permissions := make([]string, 0, len(user.Permissions))
	for _, permission := range user.Permissions {
		permissions = append(permissions, permission.Name)
	}

	resp := MeResponse{
		ID:          user.ID,
		Alias:       user.Alias,
		Details:     user.Details,
		Roles:       roles,
		Permissions: permissions,
		IsActive:    user.IsActive,
		Local:       user.Local,

		PasswordMinLength: m.cache.Snapshot().Signup.GetPasswordMinLength(),
	}

	if _, confirmed, err := m.store.GetTOTPSecret(r.Context(), user.ID); err == nil {
		resp.TOTPEnabled = confirmed
	}

	if creds, err := m.store.ListPasskeyCredentials(r.Context(), user.ID); err == nil {
		resp.PasskeyCount = len(creds)
	}

	if keys, err := m.store.ListAPIKeys(r.Context(), user.ID); err == nil {
		resp.APIKeyCount = len(keys)
	}

	httputil.JSON(w, http.StatusOK, Response[MeResponse]{Payload: resp})
}

type MePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

const minPasswordLength = 8

// MePasswordAPI changes the password of the authenticated local user.
// The current password must be provided and verified.
func (m *Auth) MePasswordAPI(w http.ResponseWriter, r *http.Request) {
	// non-sanitized read; the stored bcrypt hash is needed for verification
	user := m.xUser(w, r)
	if user == nil {
		return
	}

	if !user.Local {
		httputil.HandleError(w, httputil.NewError("password is managed by an external identity provider", nil, http.StatusForbidden))
		return
	}

	var req MePasswordRequest
	if err := httputil.Decode(r, &req); err != nil {
		httputil.HandleError(w, httputil.NewError("cannot decode request", err, http.StatusBadRequest))
		return
	}

	if msg := m.cache.Snapshot().Signup.passwordLengthError(req.NewPassword); msg != "" {
		httputil.HandleError(w, httputil.NewError("new "+msg, nil, http.StatusBadRequest))
		return
	}

	attemptKey := passwordAttemptUserKey(user.ID)
	wait, err := m.reservePasswordAttempt(r.Context(), attemptKey)
	if err != nil {
		httputil.HandleError(w, httputil.NewError("cannot check password attempts", err, http.StatusInternalServerError))
		return
	}
	if wait > 0 {
		httputil.HandleError(w, httputil.NewError(setPasswordWait(w, wait), nil, http.StatusTooManyRequests))
		return
	}

	current, _ := user.Details["password"].(string)
	if current == "" || compareBcryptBase64(current, req.CurrentPassword) != nil {
		httputil.HandleError(w, httputil.NewError("current password not match", nil, http.StatusUnauthorized))
		return
	}

	m.clearPasswordAttempts(r.Context(), attemptKey)

	if err := m.store.UpdateUserPassword(userCtx(r), user.ID, req.NewPassword); err != nil {
		httputil.HandleError(w, httputil.NewError("cannot update password", err, http.StatusInternalServerError))
		return
	}

	// Apply immediately here; peers use notifications with polling as fallback.
	if err := m.cache.Reload(r.Context()); err != nil {
		httputil.HandleError(w, httputil.NewError("password updated but reload failed", err, http.StatusInternalServerError))
		return
	}

	httputil.JSON(w, http.StatusOK, Response[map[string]any]{
		Payload: map[string]any{"message": "password updated"},
	})
}

type MeLocaleRequest struct {
	// Locale is a language tag like "tr" or "pt-BR"; empty removes it.
	Locale string `json:"locale"`
}

// MeLocaleAPI sets the preferred language of the authenticated user, used
// for mails and the OIDC locale claim.
func (m *Auth) MeLocaleAPI(w http.ResponseWriter, r *http.Request) {
	user := m.xUser(w, r)
	if user == nil {
		return
	}

	var req MeLocaleRequest
	if err := httputil.Decode(r, &req); err != nil {
		httputil.HandleError(w, httputil.NewError("cannot decode request", err, http.StatusBadRequest))
		return
	}

	// nil removes the detail
	patch := map[string]any{localeKey: nil}
	if req.Locale != "" {
		locale := canonicalLocale(req.Locale)
		if locale == "" {
			httputil.HandleError(w, httputil.NewError("locale must be a language tag like en or pt-BR", nil, http.StatusBadRequest))
			return
		}

		patch[localeKey] = locale
	}

	if err := m.store.PatchUser(userCtx(r), user.ID, data.UserPatch{DetailsPatch: patch}); err != nil {
		httputil.HandleError(w, httputil.NewError("cannot update locale", err, http.StatusInternalServerError))
		return
	}

	if err := m.cache.Reload(r.Context()); err != nil {
		httputil.HandleError(w, httputil.NewError("locale updated but reload failed", err, http.StatusInternalServerError))
		return
	}

	httputil.JSON(w, http.StatusOK, Response[map[string]any]{
		Payload: map[string]any{"locale": patch[localeKey]},
	})
}
