package chain

import (
	"context"
	"encoding/json"
)

// ValidOrderStatus：校验订单状态值。
func ValidOrderStatus(s string) bool {
	switch s {
	case "", "DRAFT", "SUBMITTED", "PENDING_CONFIRMATION", "CONFIRMED", "COMPLETED", "CANCELLED":
		return true
	}
	return false
}
func (m *Manager) orderRead(ctx context.Context, role, method string, args any) (json.RawMessage, error) {
	b, e := json.Marshal(args)
	if e != nil {
		return nil, ErrProtocol
	}
	return m.use(ctx, role, func(t Transport, _ Caller) (json.RawMessage, error) {
		return run(t, method, map[string][]byte{"data": b})
	})
}
func (m *Manager) OrderByContract(ctx context.Context, role, no string) (json.RawMessage, error) {
	if !validID(no) {
		return nil, ErrProtocol
	}
	return m.orderRead(ctx, role, "GetTradeOrderByContractNo", map[string]string{"contract_no": no})
}
func (m *Manager) OrderVersion(ctx context.Context, role, id string, v int64) (json.RawMessage, error) {
	if !validID(id) || v < 1 {
		return nil, ErrProtocol
	}
	return m.orderRead(ctx, role, "GetOrderVersion", map[string]any{"order_id": id, "version": v})
}
func (m *Manager) OrderVersions(ctx context.Context, role, id string, start int64, n int) (json.RawMessage, error) {
	if !validID(id) || start < 0 || n < 1 || n > 100 {
		return nil, ErrProtocol
	}
	return m.orderRead(ctx, role, "ListOrderVersions", map[string]any{"order_id": id, "start_version": start, "limit": n})
}
func (m *Manager) OrderHistory(ctx context.Context, role, id string, start int64, n int) (json.RawMessage, error) {
	if !validID(id) || start < 0 || n < 1 || n > 100 {
		return nil, ErrProtocol
	}
	return m.orderRead(ctx, role, "ListOrderHistory", map[string]any{"order_id": id, "start_sequence": start, "limit": n})
}
func (m *Manager) Amendment(ctx context.Context, role, id string) (json.RawMessage, error) {
	if !validID(id) {
		return nil, ErrProtocol
	}
	return m.orderRead(ctx, role, "GetOrderAmendment", map[string]string{"amendment_id": id})
}
func (m *Manager) PendingAmendment(ctx context.Context, role, id string) (json.RawMessage, error) {
	if !validID(id) {
		return nil, ErrProtocol
	}
	return m.orderRead(ctx, role, "GetPendingOrderAmendment", map[string]string{"order_id": id})
}
func (m *Manager) Cancellation(ctx context.Context, role, id string) (json.RawMessage, error) {
	if !validID(id) {
		return nil, ErrProtocol
	}
	return m.orderRead(ctx, role, "GetOrderCancellation", map[string]string{"cancellation_id": id})
}
func (m *Manager) PendingCancellation(ctx context.Context, role, id string) (json.RawMessage, error) {
	if !validID(id) {
		return nil, ErrProtocol
	}
	return m.orderRead(ctx, role, "GetPendingOrderCancellation", map[string]string{"order_id": id})
}
