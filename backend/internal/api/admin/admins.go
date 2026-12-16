package admin

// Superadmin-only management of admin accounts.

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/auth"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/httpx"
)

// GET /api/admin/admins
func (h *Handler) handleListAdmins(w http.ResponseWriter, r *http.Request) {
	rows, err := h.q.ListAdmins(r.Context())
	if err != nil {
		httpx.ServerError(w, "list admins", err)
		return
	}
	items := make([]AdminView, len(rows))
	for i, a := range rows {
		items[i] = adminView(a)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type createAdminRequest struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Password string `json:"password"`
	Role     string `json:"role"` // ADMIN (default) or SUPERADMIN
}

// POST /api/admin/admins
func (h *Handler) handleCreateAdmin(w http.ResponseWriter, r *http.Request) {
	var req createAdminRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Role == "" {
		req.Role = auth.RoleAdmin
	}
	if err := auth.ValidateUsername(req.Username); err != nil {
		httpx.BadRequest(w, err.Error())
		return
	}
	email, err := auth.NormalizeEmail(req.Email)
	if err != nil {
		httpx.BadRequest(w, err.Error())
		return
	}
	if !auth.ValidRole(req.Role) {
		httpx.BadRequest(w, "role must be ADMIN or SUPERADMIN")
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		httpx.BadRequest(w, err.Error())
		return
	}

	id := auth.NewID()
	var created db.AdminUser
	err = h.inTx(r.Context(), func(q *db.Queries) error {
		err := q.CreateAdmin(r.Context(), db.CreateAdminParams{
			ID: id, Username: req.Username, Email: email, PasswordHash: hash, Role: req.Role,
		})
		if err != nil {
			return err
		}
		if err := auditTx(r, q, "admin.create", "admin_user", id,
			map[string]any{"username": req.Username, "email": email, "role": req.Role}); err != nil {
			return err
		}
		created, err = q.GetAdminByID(r.Context(), id)
		return err
	})
	if db.IsDuplicateKey(err) {
		httpx.WriteError(w, http.StatusConflict, "username or email already in use")
		return
	}
	if err != nil {
		httpx.ServerError(w, "create admin", err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, adminView(created))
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
func (h *Handler) handleUpdateAdmin(w http.ResponseWriter, r *http.Request) {
	var req updateAdminRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	if req.Role == nil && req.Status == nil && req.Password == nil {
		httpx.BadRequest(w, "nothing to update: give role, status and/or password")
		return
	}
	if req.Role != nil && !auth.ValidRole(*req.Role) {
		httpx.BadRequest(w, "role must be ADMIN or SUPERADMIN")
		return
	}
	if req.Status != nil && !auth.ValidStatus(*req.Status) {
		httpx.BadRequest(w, "status must be ACTIVE or DISABLED")
		return
	}
	var hash string
	if req.Password != nil {
		h, err := auth.HashPassword(*req.Password)
		if err != nil {
			httpx.BadRequest(w, err.Error())
			return
		}
		hash = h
	}

	id := r.PathValue("id")
	if id == me(r) && (req.Role != nil || req.Status != nil) {
		httpx.WriteError(w, http.StatusForbidden, "you can't change your own role or status")
		return
	}

	var updated db.AdminUser
	err := h.inTx(r.Context(), func(q *db.Queries) error {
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
		if err := auditTx(r, q, "admin.update", "admin_user", id, changed); err != nil {
			return err
		}
		var err error
		updated, err = q.GetAdminByID(ctx, id)
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		httpx.NotFound(w)
		return
	}
	if err != nil {
		httpx.ServerError(w, "update admin", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, adminView(updated))
}
