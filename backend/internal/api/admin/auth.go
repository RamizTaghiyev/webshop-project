package admin

// Admin login: session cookies backed by admin_sessions.
//
// The cookie holds a random token; the database stores only its sha256
// (admin_sessions.token_hash), so a leaked database doesn't leak live sessions.
// CSRF: the cookie is SameSite=Strict, and state-changing admin requests with a
// foreign Origin header are rejected (see checkOrigin).

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/auth"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/httpx"
)

// SessionCookie is the name of the admin session cookie.
const SessionCookie = "webshop_admin"

// AdminView is the public shape of an admin account (never the password hash).
type AdminView struct {
	ID          string     `json:"id"`
	Username    string     `json:"username"`
	Email       string     `json:"email"`
	Role        string     `json:"role"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	LastLoginAt *time.Time `json:"last_login_at"`
}

func adminView(a db.AdminUser) AdminView {
	v := AdminView{
		ID: a.ID, Username: a.Username, Email: a.Email,
		Role: a.Role, Status: a.Status, CreatedAt: a.CreatedAt,
	}
	if a.LastLoginAt.Valid {
		t := a.LastLoginAt.Time
		v.LastLoginAt = &t
	}
	return v
}

// currentSession is what requireAdmin puts in the request context.
type currentSession struct {
	ID    string
	Admin db.AdminUser
}

type ctxKey struct{}

func sessionFrom(ctx context.Context) currentSession {
	return ctx.Value(ctxKey{}).(currentSession)
}

// requireAdmin lets the request through only with a valid session whose admin
// has one of the given roles (any role if none are given): 401 without a valid
// session, 403 for the wrong role.
func (h *Handler) requireAdmin(next http.HandlerFunc, roles ...string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !checkOrigin(w, r) {
			return
		}
		c, err := r.Cookie(SessionCookie)
		if err != nil || c.Value == "" {
			httpx.WriteError(w, http.StatusUnauthorized, "not signed in")
			return
		}
		row, err := h.q.GetActiveSession(r.Context(), auth.HashToken(c.Value))
		if errors.Is(err, sql.ErrNoRows) {
			h.clearSessionCookie(w)
			httpx.WriteError(w, http.StatusUnauthorized, "session expired, sign in again")
			return
		}
		if err != nil {
			httpx.ServerError(w, "load session", err)
			return
		}
		if len(roles) > 0 && !hasRole(row.AdminUser.Role, roles) {
			httpx.WriteError(w, http.StatusForbidden, "forbidden")
			return
		}
		ctx := context.WithValue(r.Context(), ctxKey{}, currentSession{ID: row.SessionID, Admin: row.AdminUser})
		next(w, r.WithContext(ctx))
	})
}

func (h *Handler) requireSuperadmin(next http.HandlerFunc) http.Handler {
	return h.requireAdmin(next, auth.RoleSuperadmin)
}

func hasRole(role string, allowed []string) bool {
	for _, a := range allowed {
		if role == a {
			return true
		}
	}
	return false
}

// checkOrigin rejects state-changing requests sent from another site. Browsers
// set Origin on cross-site POST/PATCH/DELETE; non-browser clients usually don't.
func checkOrigin(w http.ResponseWriter, r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	if u, err := url.Parse(origin); err == nil && u.Host == r.Host {
		return true
	}
	httpx.WriteError(w, http.StatusForbidden, "cross-origin request rejected")
	return false
}

func (h *Handler) setSessionCookie(w http.ResponseWriter, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookie,
		Value:    token,
		Path:     "/api/admin",
		Expires:  expires,
		MaxAge:   int(time.Until(expires).Seconds()),
		HttpOnly: true,
		Secure:   h.auth.CookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
}

func (h *Handler) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookie,
		Value:    "",
		Path:     "/api/admin",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   h.auth.CookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
}

type loginRequest struct {
	Login    string `json:"login"` // username or email
	Password string `json:"password"`
}

// POST /api/admin/login
func (h *Handler) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !checkOrigin(w, r) {
		return
	}
	var req loginRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	req.Login = strings.TrimSpace(req.Login)
	if req.Login == "" || req.Password == "" {
		httpx.BadRequest(w, "login and password are required")
		return
	}
	ctx := r.Context()

	a, err := h.q.GetAdminForLogin(ctx, db.GetAdminForLoginParams{Login: req.Login})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		httpx.ServerError(w, "login: load admin", err)
		return
	}
	// Same response (and same bcrypt cost) for unknown user, wrong password and
	// disabled account, so the endpoint doesn't reveal which accounts exist.
	if !auth.CheckPassword(a.PasswordHash, req.Password) || a.Status != auth.StatusActive {
		httpx.WriteError(w, http.StatusUnauthorized, "invalid login or password")
		return
	}

	token, err := auth.NewToken()
	if err != nil {
		httpx.ServerError(w, "login: token", err)
		return
	}
	expires := time.Now().UTC().Add(h.auth.SessionTTL).Truncate(time.Second)
	sessionID := auth.NewID()
	err = h.q.CreateAdminSession(ctx, db.CreateAdminSessionParams{
		ID: sessionID, AdminID: a.ID, TokenHash: auth.HashToken(token), ExpiresAt: expires,
	})
	if err != nil {
		httpx.ServerError(w, "login: create session", err)
		return
	}
	if err := h.q.TouchAdminLogin(ctx, a.ID); err != nil {
		log.Printf("login: update last_login_at: %v", err)
	}
	if err := h.q.DeleteStaleSessions(ctx); err != nil {
		log.Printf("login: delete stale sessions: %v", err)
	}
	if err := db.Audit(ctx, h.q, a.ID, "admin.login", "admin_session", sessionID, nil); err != nil {
		log.Printf("login: %v", err)
	}

	a.LastLoginAt = sql.NullTime{Time: time.Now().UTC(), Valid: true}
	h.setSessionCookie(w, token, expires)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"admin": adminView(a), "expires_at": expires})
}

// POST /api/admin/logout. Works without a valid session too, so a stale cookie
// can always be cleared.
func (h *Handler) handleLogout(w http.ResponseWriter, r *http.Request) {
	if !checkOrigin(w, r) {
		return
	}
	if c, err := r.Cookie(SessionCookie); err == nil && c.Value != "" {
		if err := h.q.RevokeSession(r.Context(), auth.HashToken(c.Value)); err != nil {
			httpx.ServerError(w, "logout: revoke session", err)
			return
		}
	}
	h.clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

// GET /api/admin/me
func (h *Handler) handleMe(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, adminView(sessionFrom(r.Context()).Admin))
}

type changePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

// POST /api/admin/me/password: change your own password; signs out your other sessions.
func (h *Handler) handleChangeOwnPassword(w http.ResponseWriter, r *http.Request) {
	var req changePasswordRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	cur := sessionFrom(r.Context())
	if !auth.CheckPassword(cur.Admin.PasswordHash, req.CurrentPassword) {
		httpx.WriteError(w, http.StatusForbidden, "current password is wrong")
		return
	}
	hash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		httpx.BadRequest(w, err.Error())
		return
	}
	err = h.inTx(r.Context(), func(q *db.Queries) error {
		if err := q.UpdateAdminPassword(r.Context(), db.UpdateAdminPasswordParams{PasswordHash: hash, ID: cur.Admin.ID}); err != nil {
			return err
		}
		if err := q.RevokeAdminSessions(r.Context(), db.RevokeAdminSessionsParams{AdminID: cur.Admin.ID, KeepSessionID: cur.ID}); err != nil {
			return err
		}
		return db.Audit(r.Context(), q, cur.Admin.ID, "admin.password_change", "admin_user", cur.Admin.ID, nil)
	})
	if err != nil {
		httpx.ServerError(w, "change password", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// expiredSessionKeep is how long an expired session row is kept before the
// sweeper deletes it.
const expiredSessionKeep = 24 * time.Hour

// DeleteExpiredSessions deletes the sessions that expired more than
// expiredSessionKeep before now and returns how many it deleted.
func (h *Handler) DeleteExpiredSessions(ctx context.Context, now time.Time) (int64, error) {
	return h.q.DeleteExpiredSessions(ctx, now.Add(-expiredSessionKeep))
}
