package integration

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/api/admin"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/auth"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
)

type authHarness struct {
	t    *testing.T
	conn *sql.DB
	h    http.Handler
}

// do sends a request with an optional JSON body and session cookie.
func (a authHarness) do(method, path, body, cookie string, hdr ...string) *httptest.ResponseRecorder {
	a.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: admin.SessionCookie, Value: cookie})
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, req)
	return rec
}

func (a authHarness) expect(rec *httptest.ResponseRecorder, want int, what string) {
	a.t.Helper()
	if rec.Code != want {
		a.t.Fatalf("%s: status %d, want %d; body: %s", what, rec.Code, want, rec.Body)
	}
}

// login signs in and returns the session cookie value.
func (a authHarness) login(login, password string) string {
	a.t.Helper()
	rec := a.do("POST", "/api/admin/login", `{"login":"`+login+`","password":"`+password+`"}`, "")
	a.expect(rec, http.StatusOK, "login "+login)
	for _, c := range rec.Result().Cookies() {
		if c.Name == admin.SessionCookie {
			if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/api/admin" {
				a.t.Fatalf("session cookie flags: %+v", c)
			}
			return c.Value
		}
	}
	a.t.Fatal("login set no session cookie")
	return ""
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode: %v; body: %s", err, rec.Body)
	}
	return v
}

func TestAdminAuthIntegration(t *testing.T) {
	t.Parallel() // each test has its own database
	conn := newTestDB(t)
	a := authHarness{t: t, conn: conn, h: newTestHandler(t, conn)}
	ctx := context.Background()
	q := db.New(conn)

	// Bootstrap a superadmin the way the CLI does.
	hash, err := auth.HashPassword("super-secret-pw")
	if err != nil {
		t.Fatal(err)
	}
	superID := auth.NewID()
	if err := q.CreateAdmin(ctx, db.CreateAdminParams{
		ID: superID, Username: "root", Email: "root@example.com", PasswordHash: hash, Role: auth.RoleSuperadmin,
	}); err != nil {
		t.Fatal(err)
	}

	t.Run("signed out", func(t *testing.T) {
		a.expect(a.do("GET", "/api/admin/me", "", ""), 401, "me without cookie")
		a.expect(a.do("GET", "/api/admin/me", "", "bogus-token"), 401, "me with bogus cookie")
		a.expect(a.do("GET", "/api/admin/admins", "", ""), 401, "admins without cookie")
	})

	t.Run("bad logins", func(t *testing.T) {
		a.expect(a.do("POST", "/api/admin/login", `{"login":"root","password":"wrong-password"}`, ""), 401, "wrong password")
		a.expect(a.do("POST", "/api/admin/login", `{"login":"nobody","password":"super-secret-pw"}`, ""), 401, "unknown user")
		a.expect(a.do("POST", "/api/admin/login", `{"login":"seed","password":"!"}`, ""), 401, "disabled seed admin")
		a.expect(a.do("POST", "/api/admin/login", `{"login":"root"}`, ""), 400, "missing password")
		a.expect(a.do("POST", "/api/admin/login", `{"login":"root","password":"x","extra":1}`, ""), 400, "unknown field")
		req := httptest.NewRequest("POST", "/api/admin/login", strings.NewReader("login=root&password=super-secret-pw"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		a.h.ServeHTTP(rec, req)
		a.expect(rec, 415, "form-encoded login")
		a.expect(a.do("POST", "/api/admin/login", `{"login":"root","password":"super-secret-pw"}`, "",
			"Origin", "https://evil.example"), 403, "cross-origin login")
	})

	superCookie := a.login("root", "super-secret-pw")
	a.login("ROOT@example.com", "super-secret-pw") // email works too, case-insensitive

	t.Run("token stored hashed", func(t *testing.T) {
		var n int
		if err := conn.QueryRow("SELECT COUNT(*) FROM admin_sessions WHERE token_hash = ?", auth.HashToken(superCookie)).Scan(&n); err != nil || n != 1 {
			t.Fatalf("session by hash: n=%d err=%v", n, err)
		}
		if err := conn.QueryRow("SELECT COUNT(*) FROM admin_sessions WHERE token_hash = ?", superCookie).Scan(&n); err != nil || n != 0 {
			t.Fatalf("raw token stored: n=%d err=%v", n, err)
		}
	})

	t.Run("me", func(t *testing.T) {
		me := decode[admin.AdminView](t, a.do("GET", "/api/admin/me", "", superCookie))
		if me.ID != superID || me.Role != "SUPERADMIN" || me.LastLoginAt == nil {
			t.Fatalf("me = %+v", me)
		}
		if strings.Contains(a.do("GET", "/api/admin/me", "", superCookie).Body.String(), "password") {
			t.Fatal("password hash leaked")
		}
	})

	var adminID string
	t.Run("superadmin creates an admin", func(t *testing.T) {
		rec := a.do("POST", "/api/admin/admins", `{"username":"alice","email":"Alice@Example.com","password":"alice-password"}`, superCookie)
		a.expect(rec, 201, "create admin")
		v := decode[admin.AdminView](t, rec)
		if v.Role != "ADMIN" || v.Status != "ACTIVE" || v.Email != "alice@example.com" {
			t.Fatalf("created = %+v", v)
		}
		adminID = v.ID
		a.expect(a.do("POST", "/api/admin/admins", `{"username":"alice","email":"other@example.com","password":"alice-password"}`, superCookie), 409, "duplicate username")
		a.expect(a.do("POST", "/api/admin/admins", `{"username":"bob","email":"bob@example.com","password":"short"}`, superCookie), 400, "weak password")
		a.expect(a.do("POST", "/api/admin/admins", `{"username":"b","email":"bob@example.com","password":"bob-password"}`, superCookie), 400, "bad username")
		a.expect(a.do("POST", "/api/admin/admins", `{"username":"bob","email":"not-an-email","password":"bob-password"}`, superCookie), 400, "bad email")
		a.expect(a.do("POST", "/api/admin/admins", `{"username":"bob","email":"bob@example.com","password":"bob-password","role":"OWNER"}`, superCookie), 400, "bad role")

		list := decode[struct{ Items []admin.AdminView }](t, a.do("GET", "/api/admin/admins", "", superCookie))
		if len(list.Items) != 3 { // seed, root, alice
			t.Fatalf("list = %+v", list.Items)
		}
	})

	aliceCookie := a.login("alice", "alice-password")

	t.Run("role checks", func(t *testing.T) {
		a.expect(a.do("GET", "/api/admin/me", "", aliceCookie), 200, "admin me")
		a.expect(a.do("GET", "/api/admin/admins", "", aliceCookie), 403, "admin lists admins")
		a.expect(a.do("POST", "/api/admin/admins", `{"username":"eve","email":"eve@example.com","password":"eve-password"}`, aliceCookie), 403, "admin creates admin")
		a.expect(a.do("PATCH", "/api/admin/admins/"+superID, `{"status":"DISABLED"}`, aliceCookie), 403, "admin disables superadmin")
	})

	t.Run("superadmin can't lock themselves out", func(t *testing.T) {
		a.expect(a.do("PATCH", "/api/admin/admins/"+superID, `{"role":"ADMIN"}`, superCookie), 403, "demote self")
		a.expect(a.do("PATCH", "/api/admin/admins/"+superID, `{"status":"DISABLED"}`, superCookie), 403, "disable self")
		a.expect(a.do("PATCH", "/api/admin/admins/"+auth.NewID(), `{"status":"DISABLED"}`, superCookie), 404, "unknown id")
		a.expect(a.do("PATCH", "/api/admin/admins/"+adminID, `{}`, superCookie), 400, "empty patch")
	})

	t.Run("disable signs out, enable + reset password", func(t *testing.T) {
		a.expect(a.do("PATCH", "/api/admin/admins/"+adminID, `{"status":"DISABLED"}`, superCookie), 200, "disable alice")
		a.expect(a.do("GET", "/api/admin/me", "", aliceCookie), 401, "disabled alice's session")
		a.expect(a.do("POST", "/api/admin/login", `{"login":"alice","password":"alice-password"}`, ""), 401, "disabled alice logs in")

		v := decode[admin.AdminView](t, a.do("PATCH", "/api/admin/admins/"+adminID, `{"status":"ACTIVE","password":"new-alice-password"}`, superCookie))
		if v.Status != "ACTIVE" {
			t.Fatalf("after enable: %+v", v)
		}
		a.expect(a.do("POST", "/api/admin/login", `{"login":"alice","password":"alice-password"}`, ""), 401, "old password")
		aliceCookie = a.login("alice", "new-alice-password")

		v = decode[admin.AdminView](t, a.do("PATCH", "/api/admin/admins/"+adminID, `{"role":"SUPERADMIN"}`, superCookie))
		if v.Role != "SUPERADMIN" {
			t.Fatalf("after promote: %+v", v)
		}
		a.expect(a.do("GET", "/api/admin/admins", "", aliceCookie), 200, "promoted alice lists admins")
	})

	t.Run("change own password", func(t *testing.T) {
		other := a.login("alice", "new-alice-password")
		a.expect(a.do("POST", "/api/admin/me/password", `{"current_password":"wrong-password","new_password":"third-alice-password"}`, aliceCookie), 403, "wrong current")
		a.expect(a.do("POST", "/api/admin/me/password", `{"current_password":"new-alice-password","new_password":"short"}`, aliceCookie), 400, "weak new")
		a.expect(a.do("POST", "/api/admin/me/password", `{"current_password":"new-alice-password","new_password":"third-alice-password"}`, aliceCookie), 204, "change")
		a.expect(a.do("GET", "/api/admin/me", "", aliceCookie), 200, "current session kept")
		a.expect(a.do("GET", "/api/admin/me", "", other), 401, "other session revoked")
		a.login("alice", "third-alice-password")
	})

	t.Run("expired session", func(t *testing.T) {
		token, _ := auth.NewToken()
		if err := q.CreateAdminSession(ctx, db.CreateAdminSessionParams{
			ID: auth.NewID(), AdminID: superID, TokenHash: auth.HashToken(token),
			ExpiresAt: time.Now().UTC().Add(-time.Minute),
		}); err != nil {
			t.Fatal(err)
		}
		a.expect(a.do("GET", "/api/admin/me", "", token), 401, "expired session")
	})

	t.Run("logout", func(t *testing.T) {
		a.expect(a.do("POST", "/api/admin/logout", "", superCookie, "Origin", "https://evil.example"), 403, "cross-origin logout")
		rec := a.do("POST", "/api/admin/logout", "", superCookie)
		a.expect(rec, 204, "logout")
		if c := rec.Result().Cookies(); len(c) != 1 || c[0].MaxAge >= 0 {
			t.Fatalf("logout cookie: %+v", c)
		}
		a.expect(a.do("GET", "/api/admin/me", "", superCookie), 401, "me after logout")
		a.expect(a.do("POST", "/api/admin/logout", "", ""), 204, "logout without cookie")
	})

	t.Run("audit log", func(t *testing.T) {
		rows, err := conn.Query("SELECT action, COUNT(*) FROM audit_logs GROUP BY action")
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		got := map[string]int{}
		for rows.Next() {
			var action string
			var n int
			if err := rows.Scan(&action, &n); err != nil {
				t.Fatal(err)
			}
			got[action] = n
		}
		if got["admin.create"] != 1 || got["admin.update"] != 3 || got["admin.password_change"] != 1 || got["admin.login"] < 5 {
			t.Fatalf("audit counts: %v", got)
		}
	})
}
