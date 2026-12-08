package chain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"cross_border_trade_app/internal/config"
)

var ErrClosed = errors.New("client manager closed")
var ErrBinding = errors.New("identity binding mismatch")
var ErrDisabled = errors.New("identity disabled")
var ErrProtocol = errors.New("invalid chain response")
var ErrTransport = errors.New("SDK transport or client failure")
var ErrRejected = errors.New("chain rejected request without validated business code")

type BusinessError struct{ Code string }

func (e *BusinessError) Error() string { return e.Code }

var errorCode = regexp.MustCompile(`^ERR_[A-Z0-9_]+$`)

type Response struct {
	Code         int32
	ContractCode int32
	HasContract  bool
	Result       []byte
	TxID         string
	Gas          uint64
}

// Transport：定义链上查询传输接口。
type Transport interface {
	Query(method string, args map[string][]byte) (Response, error)
	Close() error
}
type Factory func(config.Binding) (Transport, error)
type Caller struct {
	Address    string          `json:"address"`
	Org        string          `json:"org_id"`
	NativeRole string          `json:"native_role"`
	Registered bool            `json:"registered"`
	Identity   config.Identity `json:"identity"`
}
type Manager struct {
	mu            sync.Mutex
	clients       map[string]Transport
	bindings      map[string]config.Binding
	factory       Factory
	admin, closed bool
}

func New(bindings map[string]config.Binding, f Factory, admin bool) *Manager {
	b := map[string]config.Binding{}
	for k, v := range bindings {
		b[k] = v
	}
	return &Manager{clients: map[string]Transport{}, bindings: b, factory: f, admin: admin}
}
func Available() bool {
	b, e := os.ReadFile("/proc/meminfo")
	if e != nil {
		return false
	}
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "MemAvailable:") {
			f := strings.Fields(l)
			if len(f) < 2 {
				return false
			}
			v, e := strconv.ParseInt(f[1], 10, 64)
			return e == nil && v >= 768*1024
		}
	}
	return false
}
func decode(r Response, e error) (json.RawMessage, error) {
	if r.HasContract && (r.Code != 0 || r.ContractCode != 0) {
		if errorCode.Match(r.Result) {
			return nil, &BusinessError{string(r.Result)}
		}
		return nil, ErrRejected
	}
	if e != nil {
		return nil, ErrTransport
	}
	if !r.HasContract || r.Code != 0 || r.ContractCode != 0 || !json.Valid(r.Result) {
		return nil, ErrProtocol
	}
	return append(json.RawMessage(nil), r.Result...), nil
}
func run(t Transport, method string, args map[string][]byte) (json.RawMessage, error) {
	r, e := t.Query(method, args)
	return decode(r, e)
}
func checkCaller(t Transport, b config.Binding) (Caller, error) {
	var x Caller
	r, e := run(t, "GetCallerInfo", nil)
	if e != nil {
		return x, e
	}
	if json.Unmarshal(r, &x) != nil {
		return x, ErrProtocol
	}
	i := x.Identity
	v := b.Identity
	if !x.Registered || x.Address != v.Address || x.Org != v.Org || x.NativeRole != b.NativeRole || i.ID != v.ID || i.Address != v.Address || i.Org != v.Org || i.Role != v.Role {
		return x, ErrBinding
	}
	if !i.Enabled {
		return x, ErrDisabled
	}
	return x, nil
}

// use：串行执行链上 SDK 调用。
func (m *Manager) use(ctx context.Context, role string, fn func(Transport, Caller) (json.RawMessage, error)) (json.RawMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	if m.closed {
		return nil, ErrClosed
	}
	b, ok := m.bindings[role]
	if !ok || role == "admin" && !m.admin {
		return nil, ErrBinding
	}
	t := m.clients[role]
	fresh := t == nil
	if fresh {
		var e error
		t, e = m.factory(b)
		if e != nil || t == nil {
			return nil, ErrTransport
		}
	}
	caller, e := checkCaller(t, b)
	if e != nil {
		_ = t.Close()
		delete(m.clients, role)
		return nil, e
	}
	if fresh {
		m.clients[role] = t
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	return fn(t, caller)
}
func (m *Manager) Caller(ctx context.Context, role string) (json.RawMessage, error) {
	return m.use(ctx, role, func(_ Transport, c Caller) (json.RawMessage, error) { return json.Marshal(c) })
}
func (m *Manager) Info(ctx context.Context, role string) (json.RawMessage, error) {
	return m.use(ctx, role, func(t Transport, _ Caller) (json.RawMessage, error) { return run(t, "GetContractInfo", nil) })
}
func (m *Manager) Identity(ctx context.Context, role, id string) (json.RawMessage, error) {
	if !validID(id) {
		return nil, errors.New("invalid identity ID")
	}
	return m.use(ctx, role, func(t Transport, _ Caller) (json.RawMessage, error) {
		return run(t, "GetIdentity", map[string][]byte{"identity_id": []byte(id)})
	})
}

var idRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

func validID(id string) bool { return idRE.MatchString(id) }
func (m *Manager) Order(ctx context.Context, role, id string) (json.RawMessage, error) {
	if !validID(id) {
		return nil, errors.New("invalid order ID")
	}
	return m.use(ctx, role, func(t Transport, _ Caller) (json.RawMessage, error) {
		b, _ := json.Marshal(map[string]string{"order_id": id})
		return run(t, "GetTradeOrder", map[string][]byte{"data": b})
	})
}

type Page struct {
	Items      []json.RawMessage `json:"items"`
	HasMore    bool              `json:"has_more"`
	NextCursor string            `json:"next_cursor"`
}

func (m *Manager) List(ctx context.Context, role, cursor string, size int) (Page, error) {
	return m.ListStatus(ctx, role, cursor, size, "")
}

func (m *Manager) ListStatus(ctx context.Context, role, cursor string, size int, status string) (Page, error) {
	var p Page
	if !ValidOrderStatus(status) || size < 1 || size > 100 || len(cursor) > 8192 {
		return p, errors.New("invalid pagination")
	}
	b, _ := json.Marshal(map[string]interface{}{"status": status, "page_size": size, "cursor": cursor})
	raw, e := m.use(ctx, role, func(t Transport, _ Caller) (json.RawMessage, error) {
		return run(t, "ListTradeOrders", map[string][]byte{"data": b})
	})
	if e != nil {
		return p, e
	}
	var shape struct {
		Items      json.RawMessage `json:"items"`
		HasMore    *bool           `json:"has_more"`
		NextCursor *string         `json:"next_cursor"`
	}
	if json.Unmarshal(raw, &shape) != nil || shape.HasMore == nil || shape.NextCursor == nil || len(shape.Items) == 0 || json.Unmarshal(raw, &p) != nil {
		return p, ErrProtocol
	}
	if (p.HasMore && (p.NextCursor == "" || p.NextCursor == cursor)) || (!p.HasMore && p.NextCursor != "") || len(p.Items) > size {
		return p, ErrProtocol
	}
	return p, nil
}
func (m *Manager) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil
	}
	m.closed = true
	var errs []error
	for r, t := range m.clients {
		if e := t.Close(); e != nil {
			errs = append(errs, fmt.Errorf("close %s: %w", r, e))
		}
	}
	m.clients = nil
	return errors.Join(errs...)
}
