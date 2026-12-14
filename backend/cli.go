package main

// CLI subcommands of the server binary:
//
//	server create-superadmin -username alice -email alice@example.com
//
// The password is read from the terminal without echo, or from the first line
// of stdin when it isn't a terminal (e.g. `printf '%s\n' "$PW" | server ...`).

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"golang.org/x/term"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/auth"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/config"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
)

// runCommand runs a subcommand and reports whether args named one.
func runCommand(args []string) (handled bool, err error) {
	if len(args) == 0 {
		return false, nil
	}
	switch args[0] {
	case "create-superadmin":
		return true, createSuperadmin(args[1:])
	case "-h", "-help", "--help", "help":
		fmt.Fprintln(os.Stderr, "usage:\n  server                     run the HTTP API\n  server create-superadmin -username NAME -email EMAIL")
		return true, nil
	default:
		return true, fmt.Errorf("unknown command %q (try: server help)", args[0])
	}
}

func createSuperadmin(args []string) error {
	fs := flag.NewFlagSet("create-superadmin", flag.ContinueOnError)
	username := fs.String("username", "", "login name (3-50 chars: letters, digits, _ . -)")
	email := fs.String("email", "", "email address")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := auth.ValidateUsername(*username); err != nil {
		return err
	}
	addr, err := auth.NormalizeEmail(*email)
	if err != nil {
		return err
	}

	password, err := readPassword()
	if err != nil {
		return err
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	conn, err := openDB(cfg.DB)
	if err != nil {
		return err
	}
	defer conn.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := db.New(conn).WithTx(tx)

	id := auth.NewID()
	err = q.CreateAdmin(ctx, db.CreateAdminParams{
		ID: id, Username: *username, Email: addr, PasswordHash: hash, Role: auth.RoleSuperadmin,
	})
	if err != nil {
		var me *mysql.MySQLError
		if errors.As(err, &me) && me.Number == 1062 {
			return fmt.Errorf("username %q or email %q is already in use", *username, addr)
		}
		return fmt.Errorf("create admin: %w", err)
	}
	details, _ := json.Marshal(map[string]string{"username": *username, "via": "cli"})
	err = q.InsertAuditLog(ctx, db.InsertAuditLogParams{
		ID: auth.NewID(), Action: "admin.bootstrap", EntityType: "admin_user",
		EntityID: sql.NullString{String: id, Valid: true}, Details: details,
	})
	if err != nil {
		return fmt.Errorf("audit log: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	fmt.Printf("created superadmin %s (%s), id %s\n", *username, addr, id)
	return nil
}

// readPassword prompts twice on a terminal, or reads one line from piped stdin.
func readPassword() (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && err != io.EOF {
			return "", fmt.Errorf("read password from stdin: %w", err)
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	fmt.Fprint(os.Stderr, "Password: ")
	p1, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	fmt.Fprint(os.Stderr, "Repeat password: ")
	p2, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	if string(p1) != string(p2) {
		return "", fmt.Errorf("passwords don't match")
	}
	return string(p1), nil
}
