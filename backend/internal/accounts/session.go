package accounts

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"sync"
	"time"

	"cross_border_trade_app/internal/config"
)

var (
	ErrCredentials      = errors.New("invalid credentials")
	ErrSession          = errors.New("invalid or expired session")
	ErrCSRF             = errors.New("invalid csrf proof")
	ErrRate             = errors.New("login limited")
	ErrChainDenied      = errors.New("chain identity unavailable for account")
	ErrChainUnavailable = errors.New("chain verification temporarily unavailable")
)

const IdleSeconds int64 = 30 * 60
const AbsoluteSeconds int64 = 8 * 60 * 60

// Checker：校验链上调用者与账户绑定关系。
type Checker func(context.Context, Account) error

type Auth struct {
	store       Store
	check       Checker
	now         func() time.Time
	dummy       string
	loginMu     sync.Mutex
	checkSlots  chan struct{}
	globalStart int64
	globalCount int
	failures    map[string]attempts // bounded by the seven fixed usernames
}
type attempts struct {
	start int64
	count int
}
type LoginResult struct {
	Account           Account
	Token, CSRF       string
	AbsoluteExpiresAt int64
}
type credential struct {
	Account
	hash       string
	generation int64
}

const credentialSQL = `SELECT ` + columns + `,password_hash,(SELECT coalesce(max(id),0) FROM auth_events WHERE account_id=accounts.id AND event_type IN ('PASSWORD_CHANGE','PASSWORD_RESET','ACCOUNT_DISABLE','ACCOUNT_ENABLE')) FROM accounts WHERE username=?`

func readCredential(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, name string) (credential, error) {
	var c credential
	e := q.QueryRowContext(ctx, credentialSQL, name).Scan(&c.ID, &c.Username, &c.Role, &c.IdentityID, &c.Address, &c.Org, &c.NativeRole, &c.Enabled, &c.hash, &c.generation)
	return c, e
}
func NewAuth(store Store, check Checker) (*Auth, error) {
	if store.DB == nil || check == nil {
		return nil, errors.New("auth dependencies required")
	}
	dummy, e := Hash([]byte("non-account dummy password for timing"))
	if e != nil {
		return nil, e
	}
	return &Auth{store: store, check: check, now: time.Now, dummy: dummy, failures: map[string]attempts{}, checkSlots: make(chan struct{}, 2)}, nil
}
func (a *Auth) checkIdentity(ctx context.Context, account Account) error {
	if ctx.Err() != nil {
		return ErrChainUnavailable
	}
	select {
	case a.checkSlots <- struct{}{}:
		defer func() { <-a.checkSlots }()
	default:
		return ErrChainUnavailable
	}
	return a.check(ctx, account)
}
func known(name string) bool {
	for _, r := range config.Roles {
		if r == name {
			return true
		}
	}
	return false
}
func randomToken() (string, []byte, error) {
	var b [32]byte
	if _, e := rand.Read(b[:]); e != nil {
		return "", nil, e
	}
	defer clear(b[:])
	s := base64.RawURLEncoding.EncodeToString(b[:])
	h := sha256.Sum256(b[:])
	return s, h[:], nil
}
func tokenHash(s string) ([]byte, bool) {
	if len(s) != 43 {
		return nil, false
	}
	b, e := base64.RawURLEncoding.Strict().DecodeString(s)
	if e != nil || len(b) != 32 {
		return nil, false
	}
	defer clear(b)
	h := sha256.Sum256(b)
	return h[:], true
}
func (a *Auth) failure(ctx context.Context, user string, id int64) error {
	if known(user) {
		n := a.now().Unix()
		f := a.failures[user]
		if n < f.start || n-f.start >= 300 {
			f = attempts{start: n}
		}
		f.count++
		a.failures[user] = f
	}
	var account any
	if id > 0 {
		account = id
	}
	_, e := a.store.DB.ExecContext(ctx, "INSERT INTO auth_events(account_id,event_type,occurred_at) VALUES(?,'LOGIN_FAILURE',?)", account, a.now().Unix())
	return e
}

// Login：处理账户登录与会话管理
func (a *Auth) Login(ctx context.Context, user string, p []byte, oldToken string) (LoginResult, error) {
	var out LoginResult
	if !a.loginMu.TryLock() {
		return out, ErrRate
	}
	defer a.loginMu.Unlock()
	if e := ctx.Err(); e != nil {
		return out, e
	}
	n := a.now().Unix()
	if n < a.globalStart || n-a.globalStart >= 60 {
		a.globalStart = n
		a.globalCount = 0
	}
	if a.globalCount >= 30 {
		return out, ErrRate
	}
	a.globalCount++
	if f, ok := a.failures[user]; ok && n >= f.start && n-f.start < 300 && f.count >= 5 {
		return out, ErrRate
	}
	c, e := readCredential(ctx, a.store.DB, user)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return out, e
	}
	found := e == nil && known(user)
	h := a.dummy
	if found && c.Enabled {
		h = c.hash
	}
	verified := Verify(p, h)
	if !found || !c.Enabled || !verified {
		if e = a.failure(ctx, user, c.ID); e != nil {
			return out, e
		}
		return out, ErrCredentials
	}
	if e = a.checkIdentity(ctx, c.Account); e != nil {
		if errors.Is(e, ErrChainDenied) {
			if e = a.revokeAccount(ctx, c.ID); e != nil {
				return out, e
			}
			if e = a.failure(ctx, user, c.ID); e != nil {
				return out, e
			}
			return out, ErrCredentials
		}
		return out, ErrChainUnavailable
	}
	token, th, e := randomToken()
	if e != nil {
		return out, e
	}
	csrf, ch, e := randomToken()
	if e != nil {
		return out, e
	}
	tx, e := a.store.DB.BeginTx(ctx, nil)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	fresh, e := readCredential(ctx, tx, user)
	if e != nil {
		return out, e
	}
	if !fresh.Enabled || fresh != c {
		return out, ErrCredentials
	}
	n = a.now().Unix()
	if old, ok := tokenHash(oldToken); ok {
		var id int64
		e = tx.QueryRowContext(ctx, "SELECT account_id FROM sessions WHERE token_hash=? AND revoked_at IS NULL", old).Scan(&id)
		if e == nil {
			if _, e = tx.ExecContext(ctx, "UPDATE sessions SET revoked_at=max(?,created_at) WHERE token_hash=? AND revoked_at IS NULL", n, old); e != nil {
				return out, e
			}
			if e = event(ctx, tx, id, "SESSION_REVOKE", n); e != nil {
				return out, e
			}
		} else if !errors.Is(e, sql.ErrNoRows) {
			return out, e
		}
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO sessions(token_hash,account_id,csrf_hash,created_at,last_seen_at,idle_expires_at,absolute_expires_at) VALUES(?,?,?,?,?,?,?)", th, c.ID, ch, n, n, n+IdleSeconds, n+AbsoluteSeconds); e != nil {
		return out, e
	}
	if e = event(ctx, tx, c.ID, "LOGIN_SUCCESS", n); e != nil {
		return out, e
	}
	if e = tx.Commit(); e != nil {
		return out, e
	}
	delete(a.failures, user)
	return LoginResult{c.Account, token, csrf, n + AbsoluteSeconds}, nil
}

type sessionRow struct {
	Account
	csrf                          []byte
	created, last, idle, absolute int64
	revoked                       sql.NullInt64
}

const sessionSQL = `SELECT a.id,a.username,a.role,a.identity_id,a.address,a.org_id,a.native_role,a.enabled,s.csrf_hash,s.created_at,s.last_seen_at,s.idle_expires_at,s.absolute_expires_at,s.revoked_at FROM sessions s JOIN accounts a ON a.id=s.account_id WHERE s.token_hash=?`

func readSession(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, h []byte, n int64) (sessionRow, error) {
	var s sessionRow
	e := q.QueryRowContext(ctx, sessionSQL, h).Scan(&s.ID, &s.Username, &s.Role, &s.IdentityID, &s.Address, &s.Org, &s.NativeRole, &s.Enabled, &s.csrf, &s.created, &s.last, &s.idle, &s.absolute, &s.revoked)
	if errors.Is(e, sql.ErrNoRows) {
		return s, ErrSession
	}
	if e != nil {
		return s, e
	}
	if !s.Enabled || s.revoked.Valid || n < s.created || n < s.last || n >= s.idle || n >= s.absolute {
		return s, ErrSession
	}
	return s, nil
}
func checkCSRF(s sessionRow, proof string) error {
	h, ok := tokenHash(proof)
	if !ok || subtle.ConstantTimeCompare(h, s.csrf) != 1 {
		return ErrCSRF
	}
	return nil
}
func (a *Auth) revokeAccount(ctx context.Context, id int64) error {
	tx, e := a.store.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	n := a.now().Unix()
	if e = revoke(ctx, tx, id, n); e != nil {
		return e
	}
	if e = event(ctx, tx, id, "SESSION_REVOKE", n); e != nil {
		return e
	}
	return tx.Commit()
}

// Authenticate：处理账户登录与会话管理
func (a *Auth) Authenticate(ctx context.Context, token, proof string, unsafe bool) (Account, error) {
	h, ok := tokenHash(token)
	if !ok {
		return Account{}, ErrSession
	}
	s, e := readSession(ctx, a.store.DB, h, a.now().Unix())
	if e != nil {
		return Account{}, e
	}
	if unsafe {
		if e = checkCSRF(s, proof); e != nil {
			return Account{}, e
		}
	}
	if e = a.checkIdentity(ctx, s.Account); e != nil {
		if errors.Is(e, ErrChainDenied) {
			if e = a.revokeAccount(ctx, s.ID); e != nil {
				return Account{}, e
			}
			return Account{}, ErrSession
		}
		return Account{}, ErrChainUnavailable
	}
	tx, e := a.store.DB.BeginTx(ctx, nil)
	if e != nil {
		return Account{}, e
	}
	defer tx.Rollback()
	n := a.now().Unix()
	fresh, e := readSession(ctx, tx, h, n)
	if e != nil {
		return Account{}, e
	}
	if fresh.Account != s.Account {
		return Account{}, ErrSession
	}
	if unsafe {
		if e = checkCSRF(fresh, proof); e != nil {
			return Account{}, e
		}
	}
	idle := n + IdleSeconds
	if idle > fresh.absolute {
		idle = fresh.absolute
	}
	if _, e = tx.ExecContext(ctx, "UPDATE sessions SET last_seen_at=?,idle_expires_at=? WHERE token_hash=? AND revoked_at IS NULL", n, idle, h); e != nil {
		return Account{}, e
	}
	if e = tx.Commit(); e != nil {
		return Account{}, e
	}
	return fresh.Account, nil
}

// Logout：处理账户登录与会话管理
func (a *Auth) Logout(ctx context.Context, token, proof string) error {
	h, ok := tokenHash(token)
	if !ok {
		return ErrSession
	}
	tx, e := a.store.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	n := a.now().Unix()
	s, e := readSession(ctx, tx, h, n)
	if e != nil {
		return e
	}
	if e = checkCSRF(s, proof); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, "UPDATE sessions SET revoked_at=max(?,created_at) WHERE token_hash=? AND revoked_at IS NULL", n, h); e != nil {
		return e
	}
	if e = event(ctx, tx, s.ID, "LOGOUT", n); e != nil {
		return e
	}
	return tx.Commit()
}
