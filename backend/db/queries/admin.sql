-- Admin users, sessions and the audit log (milestone 2: admin auth).

-- name: CreateAdmin :exec
INSERT INTO admin_users (id, username, email, password_hash, role, status)
VALUES (?, ?, ?, ?, ?, 'ACTIVE');

-- name: GetAdminByID :one
SELECT * FROM admin_users WHERE id = ?;

-- GetAdminForLogin matches the username or the email (case-insensitive collation).
-- name: GetAdminForLogin :one
SELECT * FROM admin_users WHERE username = sqlc.arg(login) OR email = sqlc.arg(login) LIMIT 1;

-- name: ListAdmins :many
SELECT * FROM admin_users ORDER BY created_at, username;

-- name: UpdateAdminRole :exec
UPDATE admin_users SET role = ? WHERE id = ?;

-- name: UpdateAdminStatus :exec
UPDATE admin_users SET status = ? WHERE id = ?;

-- name: UpdateAdminPassword :exec
UPDATE admin_users SET password_hash = ? WHERE id = ?;

-- name: TouchAdminLogin :exec
UPDATE admin_users SET last_login_at = CURRENT_TIMESTAMP WHERE id = ?;

-- name: CreateAdminSession :exec
INSERT INTO admin_sessions (id, admin_id, token_hash, expires_at)
VALUES (?, ?, ?, ?);

-- GetActiveSession returns the session and its admin, only if the session is
-- neither expired nor revoked and the admin is still ACTIVE.
-- name: GetActiveSession :one
SELECT s.id AS session_id, s.expires_at, sqlc.embed(a)
FROM admin_sessions s
JOIN admin_users a ON a.id = s.admin_id
WHERE s.token_hash = ?
  AND s.revoked_at IS NULL
  AND s.expires_at > CURRENT_TIMESTAMP
  AND a.status = 'ACTIVE';

-- DeleteExpiredSessions removes sessions that expired before the cutoff
-- (revoked ones too, once expired). The sweeper calls it.
-- name: DeleteExpiredSessions :execrows
DELETE FROM admin_sessions WHERE expires_at < ?;

-- name: RevokeSession :exec
UPDATE admin_sessions SET revoked_at = CURRENT_TIMESTAMP
WHERE token_hash = ? AND revoked_at IS NULL;

-- RevokeAdminSessions signs an admin out everywhere except keepSessionID ('' = keep none).
-- name: RevokeAdminSessions :exec
UPDATE admin_sessions SET revoked_at = CURRENT_TIMESTAMP
WHERE admin_id = sqlc.arg(admin_id) AND revoked_at IS NULL AND id <> sqlc.arg(keep_session_id);

-- name: DeleteStaleSessions :exec
DELETE FROM admin_sessions
WHERE expires_at < CURRENT_TIMESTAMP - INTERVAL 7 DAY
   OR revoked_at < CURRENT_TIMESTAMP - INTERVAL 7 DAY;

-- name: InsertAuditLog :exec
INSERT INTO audit_logs (id, admin_id, action, entity_type, entity_id, details)
VALUES (?, ?, ?, ?, ?, ?);
