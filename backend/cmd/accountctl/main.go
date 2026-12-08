package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"cross_border_trade_app/internal/accounts"
	"cross_border_trade_app/internal/config"
	"cross_border_trade_app/internal/database"
	"golang.org/x/term"
)

func readSecret(f *os.File, label string) ([]byte, error) {
	fmt.Fprint(f, label)
	p, e := term.ReadPassword(int(f.Fd()))
	fmt.Fprintln(f)
	return p, e
}

// checkNewPassword：校验业务数据及状态管理
func checkNewPassword(p, q []byte, seen map[[32]byte]bool) error {
	if !bytes.Equal(p, q) {
		return errors.New("password confirmation failed")
	}
	if accounts.ValidatePassword(p) != nil {
		return fmt.Errorf("password must contain at least %d characters and at most 256 bytes; no NUL or newline", accounts.PasswordMinChars)
	}
	if seen[sha256.Sum256(p)] {
		return errors.New("initial passwords must be distinct")
	}
	return nil
}
func newPassword(f *os.File, user string, seen map[[32]byte]bool) ([]byte, error) {
	for {
		p, e := readSecret(f, fmt.Sprintf("%s new password (%d+ characters, max 256 bytes): ", user, accounts.PasswordMinChars))
		if e != nil {
			clear(p)
			return nil, e
		}
		q, e := readSecret(f, "Confirm password: ")
		if e != nil {
			clear(p)
			clear(q)
			return nil, e
		}
		e = checkNewPassword(p, q, seen)
		clear(q)
		if e == nil {
			return p, nil
		}
		clear(p)
		fmt.Fprintf(f, "%s; please re-enter password for %s.\n", e, user)
	}
}
func envOrDefault(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func run() error {
	home, e := os.UserHomeDir()
	if e != nil {
		return e
	}
	op := flag.String("action", "status", "init/status/change/reset/enable/disable")
	user := flag.String("user", "", "fixed username for local management")
	root := flag.String("data-root", filepath.Join(home, "cross_border_trade_app_data"), "private data root")
	snapshot := flag.String("snapshot", envOrDefault("CHAINTRADE_SNAPSHOT", filepath.Join(home, ".config/chaintrade/final_snapshot.json")), "verified frozen snapshot")
	sdkdir := flag.String("sdk-dir", envOrDefault("CHAINMAKER_SDK_DIR", filepath.Join(home, "chainmaker-go/tools/cmc/testdata")), "SDK config directory")
	flag.Parse()
	if flag.NArg() != 0 {
		return errors.New("unexpected argument")
	}
	switch *op {
	case "init", "status":
		if *user != "" {
			return errors.New("unexpected user")
		}
	case "change", "reset", "enable", "disable":
		ok := false
		for _, r := range config.Roles {
			if *user == r {
				ok = true
			}
		}
		if !ok {
			return errors.New("fixed username required")
		}
	default:
		return errors.New("unknown action")
	}
	c, e := config.Load(*snapshot, *sdkdir)
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	if *op != "init" {
		if _, e := os.Lstat(filepath.Join(*root, "database", "app.db")); e != nil {
			return errors.New("existing initialized database required")
		}
	}
	db, e := database.Open(ctx, *root)
	if e != nil {
		return e
	}
	defer db.Close()
	if e = database.Migrate(ctx, db); e != nil {
		return e
	}
	s := accounts.Store{DB: db}
	if *op == "init" {
		if accounts.PasswordMode == "local_demo" {
			fmt.Fprintln(os.Stderr, "WARNING: local demonstration password policy; never use for remote or production service")
		}
		n, e := s.Count(ctx)
		if e != nil {
			return e
		}
		if n != 0 {
			return accounts.ErrInitialized
		}
		tty, e := os.OpenFile("/dev/tty", os.O_RDWR, 0)
		if e != nil {
			return errors.New("interactive terminal required")
		}
		defer tty.Close()
		if !term.IsTerminal(int(tty.Fd())) {
			return errors.New("interactive terminal required")
		}
		hashes := map[string]string{}
		seen := map[[32]byte]bool{}
		for _, r := range config.Roles {
			p, e := newPassword(tty, r, seen)
			if e != nil {
				return e
			}
			d := sha256.Sum256(p)
			seen[d] = true
			h, e := accounts.Hash(p)
			clear(p)
			if e != nil {
				return e
			}
			hashes[r] = h
		}
		clear(seen)
		if e = s.Init(ctx, c.Bindings, hashes); e != nil {
			return e
		}
	} else {
		if e = s.CheckBindings(ctx, c.Bindings); e != nil {
			return e
		}
		switch *op {
		case "change", "reset":
			tty, e := os.OpenFile("/dev/tty", os.O_RDWR, 0)
			if e != nil {
				return errors.New("interactive terminal required")
			}
			defer tty.Close()
			if !term.IsTerminal(int(tty.Fd())) {
				return errors.New("interactive terminal required")
			}
			var old []byte
			if *op == "change" {
				old, e = readSecret(tty, "Current password: ")
				defer clear(old)
				if e != nil {
					return e
				}
			}
			p, e := newPassword(tty, *user, nil)
			defer clear(p)
			if e != nil {
				return e
			}
			if *op == "change" {
				e = s.ChangePassword(ctx, *user, old, p)
			} else {
				e = s.ResetPassword(ctx, *user, p)
			}
			if e != nil {
				return e
			}
		case "enable", "disable":
			if e = s.SetEnabled(ctx, *user, *op == "enable"); e != nil {
				return e
			}
		}
	}
	if e = s.CheckBindings(ctx, c.Bindings); e != nil {
		return e
	}
	if e = database.Check(ctx, db); e != nil {
		return e
	}
	enabled := 0
	for _, r := range config.Roles {
		a, e := s.Get(ctx, r)
		if e != nil {
			return e
		}
		if a.Enabled {
			enabled++
		}
	}
	var sessions, events int
	if e = db.QueryRowContext(ctx, "SELECT count(*) FROM sessions").Scan(&sessions); e != nil {
		return e
	}
	if e = db.QueryRowContext(ctx, "SELECT count(*) FROM auth_events").Scan(&events); e != nil {
		return e
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"result": "PASS", "action": *op, "accounts": 7, "enabled": enabled, "sessions": sessions, "auth_events": events, "schema_version": database.SchemaVersion, "integrity": "ok", "bindings": "PASS", "password_mode": accounts.PasswordMode, "password_min_chars": accounts.PasswordMinChars})
}
func main() {
	syscall.Umask(0077)
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, "accountctl failed; inspect local state before retrying:", e)
		os.Exit(1)
	}
}
