package api

// Superadmin-only management of admin accounts.

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/go-sql-driver/mysql"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/auth"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
)

// GET /api/admin/admins
func (s *Server) handleListAdmins(w http.ResponseWriter, r *http.Request) {
	rows, err := s.q.ListAdmins(r.Context())
	if err != nil {
		serverError(w, "list admins", err)
		return
	}
	items := make([]AdminView, len(rows))
	for i, a := range rows {
		items[i] = adminView(a)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

type createAdminRequest struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Password string `json:"password"`
	Role     string `json:"role"` // ADMIN (default) or SUPERADMIN
}

// POST /api/admin/admins
func (s *Server) handleCreateAdmin(w http.ResponseWriter, r *http.Request) {
	var req createAdminRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Role == "" {
		req.Role = auth.RoleAdmin
	}
	if err := auth.ValidateUsername(req.Username); err != nil {
		badRequest(w, err.Error())
		return
	}
	email, err := auth.NormalizeEmail(req.Email)
	if err != nil {
		badRequest(w, err.Error())
		return
	}
	if !auth.ValidRole(req.Role) {
		badRequest(w, "role must be ADMIN or SUPERADMIN")
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		badRequest(w, err.Error())
		return
	}

	me := sessionFrom(r.Context()).Admin
	id := auth.NewID()
	var created db.AdminUser
	err = s.inTx(r.Context(), func(q *db.Queries) error {
		err := q.CreateAdmin(r.Context(), db.CreateAdminParams{
			ID: id, Username: req.Username, Email: email, PasswordHash: hash, Role: req.Role,
		})
		if err != nil {
			return err
		}
		if err := s.audit(r.Context(), q, me.ID, "admin.create", "admin_user", id,
			map[string]any{"username": req.Username, "email": email, "role": req.Role}); err != nil {
			return err
		}
		created, err = q.GetAdminByID(r.Context(), id)
		return err
	})
	if isDuplicate(err) {
		writeError(w, http.StatusConflict, "username or email already in use")
		return
	}
	if err != nil {
		serverError(w, "create admin", err)
		return
	}
	writeJSON(w, http.StatusCreated, adminView(created))
}

// updateAdminRequest: every field is optional; only the given ones change.
type updateAdminRequest struct {
	Role     *string `json:"role"`
	Status   *string `json:"status"`
	Password *string `json:"password"`
}

// PATCH /api/admin/admins/{id}. Disabling an admin or resetting their password
// signs them out everywhere. You can't change your own role or status, so there
// is always at least one active superadmin.
func (s *Server) handleUpdateAdmin(w http.ResponseWriter, r *http.Request) {
	var req updateAdminRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Role == nil && req.Status == nil && req.Password == nil {
		badRequest(w, "nothing to update: give role, status and/or password")
		return
	}
	if req.Role != nil && !auth.ValidRole(*req.Role) {
		badRequest(w, "role must be ADMIN or SUPERADMIN")
		return
	}
	if req.Status != nil && !auth.ValidStatus(*req.Status) {
		badRequest(w, "status must be ACTIVE or DISABLED")
		return
	}
	var hash string
	if req.Password != nil {
		h, err := auth.HashPassword(*req.Password)
		if err != nil {
			badRequest(w, err.Error())
			return
		}
		hash = h
	}

	id := r.PathValue("id")
	me := sessionFrom(r.Context()).Admin
	if id == me.ID && (req.Role != nil || req.Status != nil) {
		writeError(w, http.StatusForbidden, "you can't change your own role or status")
		return
	}

	var updated db.AdminUser
	err := s.inTx(r.Context(), func(q *db.Queries) error {
		ctx := r.Context()
		if _, err := q.GetAdminByID(ctx, id); err != nil {
			return err
		}
		changed := map[string]any{}
		signOut := false
		if req.Role != nil {
			if err := q.UpdateAdminRole(ctx, db.UpdateAdminRoleParams{Role: *req.Role, ID: id}); err != nil {
				return err
			}
			changed["role"] = *req.Role
		}
		if req.Status != nil {
			if err := q.UpdateAdminStatus(ctx, db.UpdateAdminStatusParams{Status: *req.Status, ID: id}); err != nil {
				return err
			}
			changed["status"] = *req.Status
			signOut = signOut || *req.Status == auth.StatusDisabled
		}
		if req.Password != nil {
			if err := q.UpdateAdminPassword(ctx, db.UpdateAdminPasswordParams{PasswordHash: hash, ID: id}); err != nil {
				return err
			}
			changed["password"] = "reset"
			signOut = true
		}
		if signOut {
			if err := q.RevokeAdminSessions(ctx, db.RevokeAdminSessionsParams{AdminID: id}); err != nil {
				return err
			}
		}
		if err := s.audit(ctx, q, me.ID, "admin.update", "admin_user", id, changed); err != nil {
			return err
		}
		var err error
		updated, err = q.GetAdminByID(ctx, id)
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		notFound(w)
		return
	}
	if err != nil {
		serverError(w, "update admin", err)
		return
	}
	writeJSON(w, http.StatusOK, adminView(updated))
}

// isDuplicate reports a MySQL unique-key violation (error 1062).
func isDuplicate(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == 1062
}
