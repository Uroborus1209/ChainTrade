package main

import (
	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
	"encoding/json"
	"errors"
	"math"
)

const (
	KeyTradeRegulatoryGrant          = "trade_regulatory_grant"
	KeyTradeRegulatoryHistory        = "trade_regulatory_history"
	TradeGrantActive                 = "ACTIVE"
	TradeGrantRevoked                = "REVOKED"
	ErrTradeRegulatoryAccessRequired = "ERR_TRADE_REGULATORY_ACCESS_REQUIRED"
	ErrInvalidTradeGrantStatus       = "ERR_INVALID_TRADE_GRANT_STATUS"
)

type TradeRegulatoryGrant struct {
	OrderID       string `json:"order_id"`
	IdentityID    string `json:"identity_id"`
	Role          string `json:"role"`
	Scope         string `json:"scope"`
	Status        string `json:"status"`
	Revision      int64  `json:"revision"`
	GrantedBy     string `json:"granted_by"`
	GrantedAt     int64  `json:"granted_at"`
	RevokedBy     string `json:"revoked_by"`
	RevokedAt     int64  `json:"revoked_at"`
	RevokedReason string `json:"revoked_reason"`
	UpdatedAt     int64  `json:"updated_at"`
}
type TradeRegulatoryGrantRequest struct {
	Scope            string `json:"scope"`
	OrderID          string `json:"order_id"`
	IdentityID       string `json:"identity_id"`
	RequestID        string `json:"request_id"`
	ExpectedRevision int64  `json:"expected_revision"`
	Reason           string `json:"reason"`
}
type TradeRegulatoryGrantResult struct {
	TradeRegulatoryGrant
	RequestID string `json:"request_id"`
	TxID      string `json:"tx_id"`
}
type TradeRegulatoryGrantHistory struct {
	TradeRegulatoryGrant
	Action    string `json:"action"`
	OldStatus string `json:"old_status"`
	Reason    string `json:"reason"`
	RequestID string `json:"request_id"`
	TxID      string `json:"tx_id"`
}

func isTradeRegulatoryWrite(m string) bool {
	return m == "GrantTradeRegulatoryAccess" || m == "RevokeTradeRegulatoryAccess"
}

const (
	ScopeCargoInspection      = "CARGO_INSPECTION"
	ScopeOriginCertification  = "ORIGIN_CERTIFICATION"
	ScopeCustomsReview        = "CUSTOMS_REVIEW"
	ScopeCustomsRelease       = "CUSTOMS_RELEASE"
	KeyTradeRegulatoryIndex   = "trade_regulatory_idx_order"
	ErrInvalidRegulatoryScope = "ERR_INVALID_REGULATORY_SCOPE"
)

func tradeScopeRole(scope string) string {
	switch scope {
	case ScopeCargoInspection, ScopeOriginCertification:
		return RoleInspector
	case ScopeCustomsReview, ScopeCustomsRelease:
		return RoleCustoms
	}
	return ""
}
func tradeGrantField(order, id, scope string) string { return order + ":" + id + ":" + scope }

func validTradeGrant(g *TradeRegulatoryGrant) bool {
	if g == nil || validateID(g.OrderID) != nil || validateID(g.IdentityID) != nil || tradeScopeRole(g.Scope) == "" || tradeScopeRole(g.Scope) != g.Role || g.Revision < 1 || g.GrantedBy != adminIdentityID || g.GrantedAt <= 0 || g.UpdatedAt < g.GrantedAt {
		return false
	}
	switch g.Status {
	case TradeGrantActive:
		return g.Revision%2 == 1 && g.UpdatedAt == g.GrantedAt && g.RevokedBy == "" && g.RevokedAt == 0 && g.RevokedReason == ""
	case TradeGrantRevoked:
		return g.Revision%2 == 0 && g.RevokedBy == adminIdentityID && g.RevokedAt == g.UpdatedAt && g.RevokedAt >= g.GrantedAt && validateReason(g.RevokedReason, true) == nil
	}
	return false
}
func validTradeGrantReplay(m string, r *TradeRegulatoryGrantResult) bool {
	return r != nil && validTradeGrant(&r.TradeRegulatoryGrant) && ((m == "GrantTradeRegulatoryAccess" && r.Status == TradeGrantActive) || (m == "RevokeTradeRegulatoryAccess" && r.Status == TradeGrantRevoked))
}
func loadTradeRegulatoryGrant(order, id, scope string) (*TradeRegulatoryGrant, bool, error) {
	var g TradeRegulatoryGrant
	field := tradeGrantField(order, id, scope)
	ok, e := readJSONState(KeyTradeRegulatoryGrant, field, &g)
	if e != nil {
		return nil, false, e
	}
	if !ok {
		if e = blAbsent(KeyTradeRegulatoryIndex, field, ErrStateCorrupted); e != nil {
			return nil, false, e
		}
		if e = blAbsent(KeyTradeRegulatoryHistory, versionField(field, 1), ErrStateCorrupted); e != nil {
			return nil, false, e
		}
		return nil, false, nil
	}
	if e = blRequireIndex(KeyTradeRegulatoryIndex, field, id); e != nil {
		return nil, false, e
	}
	bad := errors.New(ErrStateCorrupted)
	if g.OrderID != order || g.IdentityID != id || g.Scope != scope || !validTradeGrant(&g) {
		return nil, false, bad
	}
	if g.Revision == math.MaxInt64 {
		return nil, false, bad
	}
	var prev *TradeRegulatoryGrantHistory
	for n := int64(1); n <= g.Revision; n++ {
		h, e := readTradeGrantHistory(order, id, scope, n)
		if e != nil {
			return nil, false, e
		}
		if prev != nil && (prev.Role != h.Role || prev.Status != h.OldStatus || prev.UpdatedAt > h.UpdatedAt || (h.Status == TradeGrantRevoked && (prev.GrantedAt != h.GrantedAt || prev.GrantedBy != h.GrantedBy))) {
			return nil, false, bad
		}
		prev = h
	}
	if prev == nil || prev.TradeRegulatoryGrant != g {
		return nil, false, bad
	}
	if e = auditTradeNextSlots(field, g.Revision, KeyTradeRegulatoryHistory); e != nil {
		return nil, false, e
	}
	return &g, true, nil
}

// 查询贸易监管授权历史
func readTradeGrantHistory(order, id, scope string, revision int64) (*TradeRegulatoryGrantHistory, error) {
	bad := errors.New(ErrStateCorrupted)
	var h TradeRegulatoryGrantHistory
	ok, e := readJSONState(KeyTradeRegulatoryHistory, versionField(tradeGrantField(order, id, scope), revision), &h)
	if e != nil {
		return nil, e
	}
	if !ok || !validTradeGrant(&h.TradeRegulatoryGrant) || h.OrderID != order || h.IdentityID != id || h.Scope != scope || h.Revision != revision || validateID(h.RequestID) != nil || h.TxID == "" || validateReason(h.Reason, h.Status == TradeGrantRevoked) != nil {
		return nil, bad
	}
	old, action := "", "GrantTradeRegulatoryAccess"
	if h.Status == TradeGrantRevoked {
		old, action = TradeGrantActive, "RevokeTradeRegulatoryAccess"
		if h.Reason != h.RevokedReason {
			return nil, bad
		}
	} else if revision > 1 {
		old = TradeGrantRevoked
	}
	if h.Action != action || h.OldStatus != old {
		return nil, bad
	}
	payload, e := hashJSON(&TradeRegulatoryGrantRequest{Scope: scope, OrderID: order, IdentityID: id, RequestID: h.RequestID, ExpectedRevision: revision - 1, Reason: h.Reason})
	if e != nil {
		return nil, e
	}
	rec, ok, e := loadRequestRecord(adminIdentityID, h.RequestID)
	if e != nil {
		return nil, e
	}
	var r TradeRegulatoryGrantResult
	if !ok || rec.Method != h.Action || rec.OrderID != order || rec.TxID != h.TxID || rec.CreatedAt != h.UpdatedAt || rec.PayloadHash != payload || json.Unmarshal([]byte(rec.Result), &r) != nil || r.TradeRegulatoryGrant != h.TradeRegulatoryGrant || r.RequestID != h.RequestID || r.TxID != h.TxID || !validTradeGrantReplay(h.Action, &r) {
		return nil, bad
	}
	return &h, nil
}

func (c *CrossBorderTradeContract) tradeGrantWrite(m string) protogo.Response {
	r, e := executeTradeGrantWrite(m)
	if e != nil {
		return sdk.Error(e.Error())
	}
	return sdk.Success(r)
}
func executeTradeGrantWrite(m string) ([]byte, error) {
	var q TradeRegulatoryGrantRequest
	if e := decodeRequest(&q); e != nil {
		return nil, e
	}
	admin, e := requireAdminIdentity()
	if e != nil {
		return nil, e
	}
	if validateID(q.OrderID) != nil || validateID(q.IdentityID) != nil || q.ExpectedRevision < 0 || validateReason(q.Reason, m == "RevokeTradeRegulatoryAccess") != nil {
		return nil, errors.New(ErrInvalidArgument)
	}
	if tradeScopeRole(q.Scope) == "" {
		return nil, errors.New(ErrInvalidRegulatoryScope)
	}
	ctx, e := newIdempotencyContext(admin, q.RequestID, m, q.OrderID, &q)
	if e != nil {
		return nil, e
	}
	replay, yes, e := checkIdempotency(ctx)
	if e != nil {
		return nil, e
	}
	if yes {
		var r TradeRegulatoryGrantResult
		if json.Unmarshal(replay, &r) != nil || r.IdentityID != q.IdentityID || r.Scope != q.Scope || r.Revision-1 != q.ExpectedRevision {
			return nil, errors.New(ErrStateCorrupted)
		}
		g, exists, e := loadTradeRegulatoryGrant(q.OrderID, q.IdentityID, q.Scope)
		if e != nil {
			return nil, e
		}
		if !exists || g.Revision < r.Revision {
			return nil, errors.New(ErrStateCorrupted)
		}
		h, e := readTradeGrantHistory(q.OrderID, q.IdentityID, q.Scope, r.Revision)
		if e != nil {
			return nil, e
		}
		if h.TradeRegulatoryGrant != r.TradeRegulatoryGrant || h.RequestID != r.RequestID || h.TxID != r.TxID || h.Action != m || h.Reason != q.Reason {
			return nil, errors.New(ErrStateCorrupted)
		}
		return replay, nil
	}
	o, e := loadOrder(q.OrderID)
	if e != nil {
		return nil, e
	}
	g, exists, e := loadTradeRegulatoryGrant(q.OrderID, q.IdentityID, q.Scope)
	if e != nil {
		return nil, e
	}
	rev := int64(0)
	old := ""
	if exists {
		rev = g.Revision
		old = g.Status
	}
	if rev != q.ExpectedRevision {
		return nil, errors.New(ErrRevisionConflict)
	}
	if rev >= math.MaxInt64-1 {
		return nil, errors.New(ErrStateCorrupted)
	}
	tx, e := getTransactionInfo()
	if e != nil {
		return nil, e
	}
	if exists && tx.Timestamp < g.UpdatedAt {
		return nil, errors.New(ErrInvalidArgument)
	}
	switch m {
	case "GrantTradeRegulatoryAccess":
		if o.Status != OrderStatusConfirmed {
			return nil, errors.New(ErrInvalidOrderStatus)
		}
		if exists && g.Status != TradeGrantRevoked {
			return nil, errors.New(ErrInvalidTradeGrantStatus)
		}
		target, e := loadIdentityByID(q.IdentityID)
		if e != nil {
			return nil, e
		}
		if target.Role != tradeScopeRole(q.Scope) {
			return nil, errors.New(ErrPermissionDenied)
		}
		if e = validateActiveIdentity(target); e != nil {
			return nil, e
		}
		if exists && g.Role != target.Role {
			return nil, errors.New(ErrStateCorrupted)
		}
		g = &TradeRegulatoryGrant{OrderID: q.OrderID, IdentityID: q.IdentityID, Role: target.Role, Scope: q.Scope, Status: TradeGrantActive, Revision: rev + 1, GrantedBy: admin.IdentityID, GrantedAt: tx.Timestamp, UpdatedAt: tx.Timestamp}
	case "RevokeTradeRegulatoryAccess":
		if !exists || g.Status != TradeGrantActive {
			return nil, errors.New(ErrInvalidTradeGrantStatus)
		}
		g.Status = TradeGrantRevoked
		g.Revision++
		g.RevokedBy = admin.IdentityID
		g.RevokedAt = tx.Timestamp
		g.RevokedReason = q.Reason
		g.UpdatedAt = tx.Timestamp
	default:
		return nil, errors.New(ErrInvalidMethod)
	}
	r := TradeRegulatoryGrantResult{TradeRegulatoryGrant: *g, RequestID: q.RequestID, TxID: tx.TxID}
	if !validTradeGrantReplay(m, &r) {
		return nil, errors.New(ErrInternal)
	}
	data, e := json.Marshal(r)
	if e != nil {
		return nil, errors.New(ErrJSONEncode)
	}
	field := tradeGrantField(q.OrderID, q.IdentityID, q.Scope)
	hf := versionField(field, g.Revision)
	if e = blAbsent(KeyTradeRegulatoryHistory, hf, ErrStateCorrupted); e != nil {
		return nil, e
	}
	h := TradeRegulatoryGrantHistory{TradeRegulatoryGrant: *g, Action: m, OldStatus: old, Reason: q.Reason, RequestID: q.RequestID, TxID: tx.TxID}
	if exists {
		e = writeJSONState(KeyTradeRegulatoryGrant, field, g)
	} else {
		e = createJSONState(KeyTradeRegulatoryGrant, field, g)
	}
	if e != nil {
		return nil, e
	}
	if !exists {
		if e = createJSONState(KeyTradeRegulatoryIndex, field, q.IdentityID); e != nil {
			return nil, e
		}
	}
	if e = createJSONState(KeyTradeRegulatoryHistory, hf, &h); e != nil {
		return nil, e
	}
	if e = createRequestRecord(&OrderRequestRecord{RequestID: ctx.RequestID, CallerID: ctx.CallerID, Method: m, OrderID: q.OrderID, PayloadHash: ctx.PayloadHash, Result: string(data), TxID: tx.TxID, CreatedAt: tx.Timestamp}); e != nil {
		return nil, e
	}
	return data, nil
}

type RegulatoryAuthorityRef struct {
	IdentityID    string `json:"identity_id"`
	Scope         string `json:"scope"`
	GrantRevision int64  `json:"grant_revision"`
}

func requireTradeRegulatoryAccess(caller *Identity, order *TradeOrder, scope string) error {
	if caller == nil || order == nil || tradeScopeRole(scope) == "" || caller.Role != tradeScopeRole(scope) {
		return errors.New(ErrTradeRegulatoryAccessRequired)
	}
	if e := validateActiveIdentity(caller); e != nil {
		return e
	}
	g, ok, e := loadTradeRegulatoryGrant(order.OrderID, caller.IdentityID, scope)
	if e != nil {
		return e
	}
	if !ok || g.Status != TradeGrantActive || g.Role != caller.Role {
		return errors.New(ErrTradeRegulatoryAccessRequired)
	}
	return nil
}
