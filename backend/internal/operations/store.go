package operations

import (
	"context"
	"cross_border_trade_app/internal/accounts"
	"cross_border_trade_app/internal/chain"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"
)

var ErrInvalid = errors.New("invalid operation")
var ErrNotFound = errors.New("operation not found")
var ErrConflict = errors.New("request ID already bound to different payload")
var hexID = regexp.MustCompile(`^[0-9a-f]{32}$`)
var txIDPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
var errCode = regexp.MustCompile(`^ERR_[A-Z0-9_]{1,124}$`)

type Gateway interface {
	Enabled() bool
	Submit(context.Context, string, string, chain.Command) error
	Verify(context.Context, string, string, chain.Command) (chain.Evidence, error)
}
type Store struct {
	DB      *sql.DB
	Gateway Gateway
}
type Operation struct {
	ID         string          `json:"operation_id"`
	AccountID  int64           `json:"-"`
	IdentityID string          `json:"identity_id"`
	Method     string          `json:"method"`
	BusinessID string          `json:"business_id"`
	RequestID  string          `json:"request_id"`
	Payload    []byte          `json:"-"`
	Hash       string          `json:"payload_hash"`
	Status     string          `json:"status"`
	Outcome    string          `json:"outcome"`
	Result     json.RawMessage `json:"result,omitempty"`
	ErrorCode  string          `json:"error_code,omitempty"`
	CreatedAt  int64           `json:"created_at"`
	UpdatedAt  int64           `json:"updated_at"`
	TxID       string          `json:"tx_id,omitempty"`
}

const cols = `o.operation_id,o.account_id,o.identity_id,o.method,o.business_id,o.request_id,o.payload,o.payload_hash,o.status,o.outcome,o.result,o.error_code,o.created_at,o.updated_at,COALESCE((SELECT tx_id FROM operation_attempts a WHERE a.operation_id=o.operation_id ORDER BY attempt_no DESC LIMIT 1),'')`

func scan(r interface{ Scan(...any) error }) (Operation, error) {
	var o Operation
	var raw []byte
	e := r.Scan(&o.ID, &o.AccountID, &o.IdentityID, &o.Method, &o.BusinessID, &o.RequestID, &o.Payload, &o.Hash, &o.Status, &o.Outcome, &raw, &o.ErrorCode, &o.CreatedAt, &o.UpdatedAt, &o.TxID)
	o.Result = raw
	if errors.Is(e, sql.ErrNoRows) {
		e = ErrNotFound
	}
	return o, e
}
func randomID(n int) (string, error) {
	b := make([]byte, n)
	_, e := rand.Read(b)
	return hex.EncodeToString(b), e
}
func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func (o Operation) command() chain.Command {
	return chain.Command{Method: o.Method, BusinessID: o.BusinessID, RequestID: o.RequestID, Payload: o.Payload}
}
func validOwner(a accounts.Account) bool { return a.ID > 0 && a.Enabled && a.IdentityID != "" }
func (s Store) Get(ctx context.Context, a accounts.Account, id string) (Operation, error) {
	if !validOwner(a) || !hexID.MatchString(id) {
		return Operation{}, ErrInvalid
	}
	return scan(s.DB.QueryRowContext(ctx, "SELECT "+cols+" FROM operations o WHERE o.account_id=? AND o.identity_id=? AND o.operation_id=?", a.ID, a.IdentityID, id))
}
func (s Store) List(ctx context.Context, a accounts.Account, after string, n int) ([]Operation, string, error) {
	if !validOwner(a) || n < 1 || n > 100 || (after != "" && !hexID.MatchString(after)) {
		return nil, "", ErrInvalid
	}
	rows, e := s.DB.QueryContext(ctx, "SELECT "+cols+" FROM operations o WHERE o.account_id=? AND o.identity_id=? AND o.operation_id>? ORDER BY o.operation_id LIMIT ?", a.ID, a.IdentityID, after, n+1)
	if e != nil {
		return nil, "", e
	}
	defer rows.Close()
	out := []Operation{}
	for rows.Next() {
		o, e := scan(rows)
		if e != nil {
			return nil, "", e
		}
		out = append(out, o)
	}
	if e = rows.Err(); e != nil {
		return nil, "", e
	}
	next := ""
	if len(out) > n {
		out = out[:n]
		next = out[n-1].ID
	}
	return out, next, nil
}

// 创建待执行的业务操作记录
func (s Store) Prepare(ctx context.Context, a accounts.Account, c chain.Command) (Operation, error) {
	if s.Gateway == nil || !s.Gateway.Enabled() {
		return Operation{}, chain.ErrWritesDisabled
	}
	if !validOwner(a) || !c.Valid(a.Username) {
		return Operation{}, ErrInvalid
	}
	id, e := randomID(16)
	if e != nil {
		return Operation{}, e
	}
	now := time.Now().Unix()
	h := digest(c.Payload)
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return Operation{}, e
	}
	defer tx.Rollback()
	var n int
	if e = tx.QueryRowContext(ctx, "SELECT count(*) FROM accounts WHERE id=? AND identity_id=? AND username=? AND role=? AND address=? AND org_id=? AND native_role=? AND enabled=1", a.ID, a.IdentityID, a.Username, a.Role, a.Address, a.Org, a.NativeRole).Scan(&n); e != nil {
		return Operation{}, e
	}
	if n != 1 {
		return Operation{}, ErrInvalid
	}
	_, e = tx.ExecContext(ctx, `INSERT INTO operations(operation_id,account_id,identity_id,method,business_id,request_id,payload,payload_hash,status,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?, 'PREPARED',?,?) ON CONFLICT(identity_id,request_id) DO NOTHING`, id, a.ID, a.IdentityID, c.Method, c.BusinessID, c.RequestID, []byte(c.Payload), h, now, now)
	if e != nil {
		return Operation{}, e
	}
	o, e := scan(tx.QueryRowContext(ctx, "SELECT "+cols+" FROM operations o WHERE o.identity_id=? AND o.request_id=?", a.IdentityID, c.RequestID))
	if e != nil {
		return Operation{}, e
	}
	if o.AccountID != a.ID || o.Method != c.Method || o.BusinessID != c.BusinessID || o.Hash != h || string(o.Payload) != string(c.Payload) {
		return Operation{}, ErrConflict
	}
	return o, tx.Commit()
}

// 预留一次业务提交机会，避免重复提交
func (s Store) claim(ctx context.Context, a accounts.Account, id string) (Operation, bool, error) {
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return Operation{}, false, e
	}
	defer tx.Rollback()
	o, e := scan(tx.QueryRowContext(ctx, "SELECT "+cols+" FROM operations o WHERE o.account_id=? AND o.identity_id=? AND o.operation_id=?", a.ID, a.IdentityID, id))
	if e != nil {
		return o, false, e
	}
	if o.Status != "PREPARED" {
		return o, false, tx.Commit()
	}
	if digest(o.Payload) != o.Hash || !o.command().Valid(a.Username) {
		return o, false, ErrInvalid
	}
	var n int
	if e = tx.QueryRowContext(ctx, "SELECT count(*) FROM accounts WHERE id=? AND identity_id=? AND username=? AND enabled=1", a.ID, a.IdentityID, a.Username).Scan(&n); e != nil {
		return o, false, e
	}
	if n != 1 {
		return o, false, ErrInvalid
	}
	txid := chain.NewTxID()
	if !txIDPattern.MatchString(txid) {
		return o, false, ErrInvalid
	}
	now := time.Now().Unix()
	if now < o.UpdatedAt {
		now = o.UpdatedAt
	}
	r, e := tx.ExecContext(ctx, "UPDATE operations SET status='SUBMITTING',updated_at=? WHERE operation_id=? AND status='PREPARED'", now, id)
	if e != nil {
		return o, false, e
	}
	n64, e := r.RowsAffected()
	if e != nil || n64 != 1 {
		return o, false, ErrConflict
	}
	_, e = tx.ExecContext(ctx, "INSERT INTO operation_attempts(tx_id,operation_id,attempt_no,submitted_at,status) VALUES(?,?,1,?,'SUBMITTING')", txid, id, now)
	if e != nil {
		return o, false, e
	}
	if e = tx.Commit(); e != nil {
		return o, false, e
	}
	o.TxID = txid
	o.Status = "SUBMITTING"
	o.UpdatedAt = now
	return o, true, nil
}
func (s Store) Execute(ctx context.Context, a accounts.Account, id string) (Operation, error) {
	if s.Gateway == nil || !s.Gateway.Enabled() {
		return Operation{}, chain.ErrWritesDisabled
	}
	if !validOwner(a) || !hexID.MatchString(id) {
		return Operation{}, ErrInvalid
	}
	o, claimed, e := s.claim(ctx, a, id)
	if e != nil || !claimed {
		return o, e
	}
	_ = s.Gateway.Submit(ctx, a.Username, o.TxID, o.command())
	ev, err := s.Gateway.Verify(ctx, a.Username, o.TxID, o.command())
	return s.finish(a, o, ev, err, false)
}
func (s Store) Reconcile(ctx context.Context, a accounts.Account, id string) (Operation, error) {
	o, e := s.Get(ctx, a, id)
	if e != nil {
		return o, e
	}
	if o.Status != "SUBMITTING" && o.Status != "UNKNOWN" {
		return o, nil
	}
	if s.Gateway == nil || o.TxID == "" || digest(o.Payload) != o.Hash || !o.command().Valid(a.Username) {
		return o, ErrInvalid
	}
	ev, err := s.Gateway.Verify(ctx, a.Username, o.TxID, o.command())
	return s.finish(a, o, ev, err, true)
}
func (s Store) finish(a accounts.Account, o Operation, ev chain.Evidence, verifyErr error, reconcile bool) (Operation, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return o, e
	}
	defer tx.Rollback()
	current, e := scan(tx.QueryRowContext(ctx, "SELECT "+cols+" FROM operations o WHERE o.account_id=? AND o.identity_id=? AND o.operation_id=?", a.ID, a.IdentityID, o.ID))
	if e != nil {
		return o, e
	}
	if current.Status != "SUBMITTING" && current.Status != "UNKNOWN" {
		return current, tx.Commit()
	}
	if current.TxID != o.TxID {
		return current, ErrConflict
	}
	status, outcome, attempt, code := "UNKNOWN", "", "UNKNOWN", "CHAIN_UNCONFIRMED"
	var result []byte
	if verifyErr == nil && ev.TxID == o.TxID {
		switch {
		case ev.Outcome == "SUCCESS" && len(ev.Result) <= 65536 && json.Valid(ev.Result):
			status, outcome, attempt, code = "CONFIRMED", "SUCCESS", "SUCCESS", ""
			result = ev.Result
		case ev.Outcome == "REJECTED" && errCode.MatchString(ev.ErrorCode):
			status, outcome, attempt, code = "REJECTED", "REJECTED", "REJECTED", ev.ErrorCode
		}
	}
	if outcome != "" && (reconcile || current.Status == "UNKNOWN") {
		status = "RECONCILED"
	}
	now := time.Now().Unix()
	if now < current.UpdatedAt {
		now = current.UpdatedAt
	}
	var value any
	if result != nil {
		value = result
	}
	if _, e = tx.ExecContext(ctx, "UPDATE operation_attempts SET status=?,checked_at=?,error_code=? WHERE tx_id=? AND operation_id=?", attempt, now, code, o.TxID, o.ID); e != nil {
		return current, e
	}
	if _, e = tx.ExecContext(ctx, "UPDATE operations SET status=?,outcome=?,result=?,error_code=?,updated_at=? WHERE operation_id=?", status, outcome, value, code, now, o.ID); e != nil {
		return current, e
	}
	current.Status, current.Outcome, current.Result, current.ErrorCode, current.UpdatedAt = status, outcome, result, code, now
	return current, tx.Commit()
}
