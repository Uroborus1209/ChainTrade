package accounts

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"cross_border_trade_app/internal/config"
)

var ErrAccount = errors.New("account unavailable or binding mismatch")
var ErrInitialized = errors.New("accounts already initialized or partial data exists")
var ErrConflict = errors.New("account changed concurrently")

type Account struct {
	ID                                                   int64
	Username, Role, IdentityID, Address, Org, NativeRole string
	Enabled                                              bool
}
type Store struct{ DB *sql.DB }

const columns = "id,username,role,identity_id,address,org_id,native_role,enabled"

func scan(row interface{ Scan(...any) error }) (Account, error) {
	var a Account
	e := row.Scan(&a.ID, &a.Username, &a.Role, &a.IdentityID, &a.Address, &a.Org, &a.NativeRole, &a.Enabled)
	return a, e
}
func (s Store) Get(ctx context.Context, user string) (Account, error) {
	return scan(s.DB.QueryRowContext(ctx, "SELECT "+columns+" FROM accounts WHERE username=?", user))
}
func (s Store) Count(ctx context.Context) (int, error) {
	var n int
	e := s.DB.QueryRowContext(ctx, "SELECT count(*) FROM accounts").Scan(&n)
	return n, e
}
func (s Store) CheckBindings(ctx context.Context, b map[string]config.Binding) error {
	n, e := s.Count(ctx)
	if e != nil {
		return e
	}
	if n != 7 || len(b) != 7 {
		return ErrAccount
	}
	for _, r := range config.Roles {
		a, e := s.Get(ctx, r)
		if e != nil {
			return e
		}
		v, ok := b[r]
		if !ok || a.Username != r || a.Role != v.Identity.Role || a.IdentityID != v.Identity.ID || a.Address != v.Identity.Address || a.Org != v.Identity.Org || a.NativeRole != v.NativeRole {
			return ErrAccount
		}
	}
	return nil
}

// Init：处理账户及审计记录存储
func (s Store) Init(ctx context.Context, b map[string]config.Binding, hashes map[string]string) error {
	if len(b) != 7 || len(hashes) != 7 {
		return ErrAccount
	}
	for _, r := range config.Roles {
		v, ok := b[r]
		_, key, valid := parseHash(hashes[r])
		clear(key)
		if !ok || !valid || v.Identity.Role != strings.ToUpper(r) || v.Identity.ID != strings.ToUpper(r)+"-001" || v.Identity.Address == "" || v.Identity.Org == "" || !v.Identity.Enabled {
			return ErrAccount
		}
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var n int
	if e = tx.QueryRowContext(ctx, "SELECT count(*) FROM accounts").Scan(&n); e != nil {
		return e
	}
	if n != 0 {
		return ErrInitialized
	}
	now := time.Now().Unix()
	for _, r := range config.Roles {
		v := b[r]
		i := v.Identity
		result, e := tx.ExecContext(ctx, `INSERT INTO accounts(username,role,identity_id,address,org_id,native_role,password_hash,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?)`, r, i.Role, i.ID, i.Address, i.Org, v.NativeRole, hashes[r], now, now)
		if e != nil {
			return e
		}
		id, e := result.LastInsertId()
		if e != nil {
			return e
		}
		if e = event(ctx, tx, id, "ACCOUNT_INIT", now); e != nil {
			return e
		}
	}
	return tx.Commit()
}
func event(ctx context.Context, tx *sql.Tx, id int64, kind string, now int64) error {
	_, e := tx.ExecContext(ctx, "INSERT INTO auth_events(account_id,event_type,occurred_at) VALUES(?,?,?)", id, kind, now)
	return e
}
func revoke(ctx context.Context, tx *sql.Tx, id, now int64) error {
	_, e := tx.ExecContext(ctx, "UPDATE sessions SET revoked_at=max(?,created_at) WHERE account_id=? AND revoked_at IS NULL", now, id)
	return e
}

// VerifyPassword：处理账户及审计记录存储
func (s Store) VerifyPassword(ctx context.Context, user string, p []byte) (Account, error) {
	a, e := s.Get(ctx, user)
	if e != nil || !a.Enabled {
		return Account{}, ErrAccount
	}
	var h string
	if e = s.DB.QueryRowContext(ctx, "SELECT password_hash FROM accounts WHERE id=? AND enabled=1", a.ID).Scan(&h); e != nil {
		return Account{}, ErrAccount
	}
	if !Verify(p, h) {
		return Account{}, ErrPassword
	}
	return a, nil
}
func (s Store) ChangePassword(ctx context.Context, user string, old, new []byte) error {
	return s.change(ctx, user, old, new, false)
}

// ResetPassword：处理账户及审计记录存储
func (s Store) ResetPassword(ctx context.Context, user string, new []byte) error {
	return s.change(ctx, user, nil, new, true)
}
func (s Store) change(ctx context.Context, user string, old, new []byte, reset bool) error {
	var id int64
	var h string
	var enabled bool
	if e := s.DB.QueryRowContext(ctx, "SELECT id,password_hash,enabled FROM accounts WHERE username=?", user).Scan(&id, &h, &enabled); e != nil {
		return ErrAccount
	}
	if !reset && (!enabled || !Verify(old, h)) {
		return ErrPassword
	}
	if Verify(new, h) {
		return ErrPassword
	}
	nh, e := Hash(new)
	if e != nil {
		return e
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	now := time.Now().Unix()
	res, e := tx.ExecContext(ctx, "UPDATE accounts SET password_hash=?,updated_at=max(updated_at,?) WHERE id=? AND password_hash=? AND enabled=?", nh, now, id, h, enabled)
	if e != nil {
		return e
	}
	n, e := res.RowsAffected()
	if e != nil {
		return e
	}
	if n != 1 {
		return ErrConflict
	}
	if e = revoke(ctx, tx, id, now); e != nil {
		return e
	}
	kind := "PASSWORD_CHANGE"
	if reset {
		kind = "PASSWORD_RESET"
	}
	if e = event(ctx, tx, id, kind, now); e != nil {
		return e
	}
	return tx.Commit()
}
func (s Store) SetEnabled(ctx context.Context, user string, enabled bool) error {
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var id int64
	var was bool
	if e = tx.QueryRowContext(ctx, "SELECT id,enabled FROM accounts WHERE username=?", user).Scan(&id, &was); e != nil {
		return ErrAccount
	}
	if was == enabled {
		return tx.Commit()
	}
	now := time.Now().Unix()
	if _, e = tx.ExecContext(ctx, "UPDATE accounts SET enabled=?,updated_at=max(updated_at,?) WHERE id=?", enabled, now, id); e != nil {
		return e
	}
	kind := "ACCOUNT_ENABLE"
	if !enabled {
		kind = "ACCOUNT_DISABLE"
		if e = revoke(ctx, tx, id, now); e != nil {
			return e
		}
	}
	if e = event(ctx, tx, id, kind, now); e != nil {
		return e
	}
	return tx.Commit()
}
