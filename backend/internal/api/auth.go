package api

// Admin login: session cookies backed by admin_sessions.
//
// The cookie holds a random token; the database stores only its sha256
// (admin_sessions.token_hash), so a leaked database doesn't leak live sessions.
// CSRF: the cookie is SameSite=Strict, and state-changing admin requests with a
// foreign Origin header are rejected (see checkOrigin).

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/auth"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
)

const sessionCookie = "webshop_admin"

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
func (s *Server) requireAdmin(next http.HandlerFunc, roles ...string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !checkOrigin(w, r) {
			return
		}
		c, err := r.Cookie(sessionCookie)
		if err != nil || c.Value == "" {
			writeError(w, http.StatusUnauthorized, "not signed in")
			return
		}
		row, err := s.q.GetActiveSession(r.Context(), auth.HashToken(c.Value))
		if errors.Is(err, sql.ErrNoRows) {
			s.clearSessionCookie(w)
			writeError(w, http.StatusUnauthorized, "session expired, sign in again")
			return
		}
		if err != nil {
			serverError(w, "load session", err)
			return
		}
		if len(roles) > 0 && !hasRole(row.AdminUser.Role, roles) {
			writeError(w, http.StatusForbidden, "forbidden")
			return
		}
		ctx := context.WithValue(r.Context(), ctxKey{}, currentSession{ID: row.SessionID, Admin: row.AdminUser})
		next(w, r.WithContext(ctx))
	})
}

func (s *Server) requireSuperadmin(next http.HandlerFunc) http.Handler {
	return s.requireAdmin(next, auth.RoleSuperadmin)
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
	writeError(w, http.StatusForbidden, "cross-origin request rejected")
	return false
}

func (s *Server) setSessionCookie(w http.ResponseWriter, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/api/admin",
		Expires:  expires,
		MaxAge:   int(time.Until(expires).Seconds()),
		HttpOnly: true,
		Secure:   s.auth.CookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/api/admin",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   s.auth.CookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
}

type loginRequest struct {
	Login    string `json:"login"` // username or email
	Password string `json:"password"`
}

// POST /api/admin/login
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !checkOrigin(w, r) {
		return
	}
	var req loginRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Login = strings.TrimSpace(req.Login)
	if req.Login == "" || req.Password == "" {
		badRequest(w, "login and password are required")
		return
	}
	ctx := r.Context()

	a, err := s.q.GetAdminForLogin(ctx, db.GetAdminForLoginParams{Login: req.Login})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		serverError(w, "login: load admin", err)
		return
	}
	// Same response (and same bcrypt cost) for unknown user, wrong password and
	// disabled account, so the endpoint doesn't reveal which accounts exist.
	if !auth.CheckPassword(a.PasswordHash, req.Password) || a.Status != auth.StatusActive {
		writeError(w, http.StatusUnauthorized, "invalid login or password")
		return
	}

	token, err := auth.NewToken()
	if err != nil {
		serverError(w, "login: token", err)
		return
	}
	expires := time.Now().UTC().Add(s.auth.SessionTTL).Truncate(time.Second)
	sessionID := auth.NewID()
	err = s.q.CreateAdminSession(ctx, db.CreateAdminSessionParams{
		ID: sessionID, AdminID: a.ID, TokenHash: auth.HashToken(token), ExpiresAt: expires,
	})
	if err != nil {
		serverError(w, "login: create session", err)
		return
	}
	if err := s.q.TouchAdminLogin(ctx, a.ID); err != nil {
		log.Printf("login: update last_login_at: %v", err)
	}
	if err := s.q.DeleteStaleSessions(ctx); err != nil {
		log.Printf("login: delete stale sessions: %v", err)
	}
	if err := s.audit(ctx, s.q, a.ID, "admin.login", "admin_session", sessionID, nil); err != nil {
		log.Printf("login: %v", err)
	}

	a.LastLoginAt = sql.NullTime{Time: time.Now().UTC(), Valid: true}
	s.setSessionCookie(w, token, expires)
	writeJSON(w, http.StatusOK, map[string]any{"admin": adminView(a), "expires_at": expires})
}

// POST /api/admin/logout. Works without a valid session too, so a stale cookie
// can always be cleared.
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if !checkOrigin(w, r) {
		return
	}
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		if err := s.q.RevokeSession(r.Context(), auth.HashToken(c.Value)); err != nil {
			serverError(w, "logout: revoke session", err)
			return
		}
	}
	s.clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

// GET /api/admin/me
func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, adminView(sessionFrom(r.Context()).Admin))
}

type changePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

// POST /api/admin/me/password: change your own password; signs out your other sessions.
func (s *Server) handleChangeOwnPassword(w http.ResponseWriter, r *http.Request) {
	var req changePasswordRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	cur := sessionFrom(r.Context())
	if !auth.CheckPassword(cur.Admin.PasswordHash, req.CurrentPassword) {
		writeError(w, http.StatusForbidden, "current password is wrong")
		return
	}
	hash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		badRequest(w, err.Error())
		return
	}
	err = s.inTx(r.Context(), func(q *db.Queries) error {
		if err := q.UpdateAdminPassword(r.Context(), db.UpdateAdminPasswordParams{PasswordHash: hash, ID: cur.Admin.ID}); err != nil {
			return err
		}
		if err := q.RevokeAdminSessions(r.Context(), db.RevokeAdminSessionsParams{AdminID: cur.Admin.ID, KeepSessionID: cur.ID}); err != nil {
			return err
		}
		return s.audit(r.Context(), q, cur.Admin.ID, "admin.password_change", "admin_user", cur.Admin.ID, nil)
	})
	if err != nil {
		serverError(w, "change password", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// audit writes one audit_logs row. details may be nil.
func (s *Server) audit(ctx context.Context, q *db.Queries, adminID, action, entityType, entityID string, details map[string]any) error {
	var raw json.RawMessage
	if details != nil {
		b, err := json.Marshal(details)
		if err != nil {
			return err
		}
		raw = b
	}
	err := q.InsertAuditLog(ctx, db.InsertAuditLogParams{
		ID:         auth.NewID(),
		AdminID:    sql.NullString{String: adminID, Valid: adminID != ""},
		Action:     action,
		EntityType: entityType,
		EntityID:   sql.NullString{String: entityID, Valid: entityID != ""},
		Details:    raw,
	})
	if err != nil {
		return errors.New("audit " + action + ": " + err.Error())
	}
	return nil
}

// inTx runs fn in a transaction, committing if it returns nil.
func (s *Server) inTx(ctx context.Context, fn func(q *db.Queries) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(s.q.WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit()
}
