package main

import (
	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
	"encoding/json"
	"errors"
	"math"
)

const (
	KeyBLRegulatoryGrant          = "bl_regulatory_grant"
	KeyBLRegulatoryGrantHistory   = "bl_regulatory_grant_history"
	BLGrantActive                 = "ACTIVE"
	BLGrantRevoked                = "REVOKED"
	ErrBLRegulatoryAccessRequired = "ERR_BL_REGULATORY_ACCESS_REQUIRED"
	ErrInvalidBLGrantStatus       = "ERR_INVALID_BL_GRANT_STATUS"
)

type BLRegulatoryGrant struct {
	OrderID       string `json:"order_id"`
	IdentityID    string `json:"identity_id"`
	Role          string `json:"role"`
	Status        string `json:"status"`
	Revision      int64  `json:"revision"`
	GrantedBy     string `json:"granted_by"`
	GrantedAt     int64  `json:"granted_at"`
	RevokedBy     string `json:"revoked_by"`
	RevokedAt     int64  `json:"revoked_at"`
	RevokedReason string `json:"revoked_reason"`
	UpdatedAt     int64  `json:"updated_at"`
}
type BLRegulatoryGrantRequest struct {
	OrderID          string `json:"order_id"`
	IdentityID       string `json:"identity_id"`
	RequestID        string `json:"request_id"`
	ExpectedRevision int64  `json:"expected_revision"`
	Reason           string `json:"reason"`
}
type BLRegulatoryAccessRequest struct {
	OrderID    string `json:"order_id"`
	IdentityID string `json:"identity_id"`
}
type BLRegulatorySummaryRequest struct {
	OrderID string `json:"order_id"`
}
type BLGrantResult struct {
	BLRegulatoryGrant
	RequestID string `json:"request_id"`
	TxID      string `json:"tx_id"`
}
type BLGrantHistory struct {
	BLRegulatoryGrant
	Action    string `json:"action"`
	OldStatus string `json:"old_status"`
	Reason    string `json:"reason"`
	RequestID string `json:"request_id"`
	TxID      string `json:"tx_id"`
}

func isBLGrantWrite(m string) bool {
	return m == "GrantBLRegulatoryAccess" || m == "RevokeBLRegulatoryAccess"
}
func blRegulatoryRole(r string) bool { return r == RoleCustoms || r == RoleInspector }
func validBLGrant(g *BLRegulatoryGrant) bool {
	if g == nil || validateID(g.OrderID) != nil || validateID(g.IdentityID) != nil || !blRegulatoryRole(g.Role) || g.Revision < 1 || g.GrantedBy != adminIdentityID || g.GrantedAt <= 0 || g.UpdatedAt < g.GrantedAt {
		return false
	}
	switch g.Status {
	case BLGrantActive:
		return g.Revision%2 == 1 && g.UpdatedAt == g.GrantedAt && g.RevokedBy == "" && g.RevokedAt == 0 && g.RevokedReason == ""
	case BLGrantRevoked:
		return g.Revision%2 == 0 && g.RevokedBy == adminIdentityID && g.RevokedAt == g.UpdatedAt && g.RevokedAt >= g.GrantedAt && validateReason(g.RevokedReason, true) == nil
	}
	return false
}
func validBLGrantReplay(m string, r *BLGrantResult) bool {
	return r != nil && validBLGrant(&r.BLRegulatoryGrant) && ((m == "GrantBLRegulatoryAccess" && r.Status == BLGrantActive) || (m == "RevokeBLRegulatoryAccess" && r.Status == BLGrantRevoked))
}
func loadBLGrant(order, id string) (*BLRegulatoryGrant, bool, error) {
	var g BLRegulatoryGrant
	field := order + ":" + id
	ok, e := readJSONState(KeyBLRegulatoryGrant, field, &g)
	if e != nil {
		return nil, false, e
	}
	bad := errors.New(ErrStateCorrupted)
	if !ok {
		var first BLGrantHistory
		hasHistory, readErr := readJSONState(
			KeyBLRegulatoryGrantHistory,
			versionField(field, 1),
			&first,
		)
		if readErr != nil {
			return nil, false, readErr
		}
		if hasHistory {
			return nil, false, bad
		}
		return nil, false, nil
	}
	if g.OrderID != order || g.IdentityID != id || !validBLGrant(&g) {
		return nil, false, bad
	}
	if g.Revision == math.MaxInt64 {
		return nil, false, bad
	}
	var prev *BLGrantHistory
	for n := int64(1); n <= g.Revision; n++ {
		h, e := readBLGrantHistory(order, id, n)
		if e != nil {
			return nil, false, e
		}
		if prev != nil && (prev.Role != h.Role || prev.Status != h.OldStatus || prev.UpdatedAt > h.UpdatedAt || (h.Status == BLGrantRevoked && (prev.GrantedAt != h.GrantedAt || prev.GrantedBy != h.GrantedBy))) {
			return nil, false, bad
		}
		prev = h
	}
	if prev == nil || prev.BLRegulatoryGrant != g {
		return nil, false, bad
	}
	return &g, true, nil
}

// 查询监管授权历史记录
func readBLGrantHistory(order, id string, revision int64) (*BLGrantHistory, error) {
	bad := errors.New(ErrStateCorrupted)
	var h BLGrantHistory
	ok, e := readJSONState(KeyBLRegulatoryGrantHistory, versionField(order+":"+id, revision), &h)
	if e != nil {
		return nil, e
	}
	if !ok || !validBLGrant(&h.BLRegulatoryGrant) || h.OrderID != order || h.IdentityID != id || h.Revision != revision || validateID(h.RequestID) != nil || h.TxID == "" || validateReason(h.Reason, h.Status == BLGrantRevoked) != nil {
		return nil, bad
	}
	old, action := "", "GrantBLRegulatoryAccess"
	if h.Status == BLGrantRevoked {
		old, action = BLGrantActive, "RevokeBLRegulatoryAccess"
		if h.Reason != h.RevokedReason {
			return nil, bad
		}
	} else if revision > 1 {
		old = BLGrantRevoked
	}
	if h.Action != action || h.OldStatus != old {
		return nil, bad
	}
	payload, e := hashJSON(&BLRegulatoryGrantRequest{OrderID: order, IdentityID: id, RequestID: h.RequestID, ExpectedRevision: revision - 1, Reason: h.Reason})
	if e != nil {
		return nil, e
	}
	rec, ok, e := loadRequestRecord(adminIdentityID, h.RequestID)
	if e != nil {
		return nil, e
	}
	var r BLGrantResult
	if !ok || rec.Method != h.Action || rec.OrderID != order || rec.TxID != h.TxID || rec.CreatedAt != h.UpdatedAt || rec.PayloadHash != payload || json.Unmarshal([]byte(rec.Result), &r) != nil || r.BLRegulatoryGrant != h.BLRegulatoryGrant || r.RequestID != h.RequestID || r.TxID != h.TxID || !validBLGrantReplay(h.Action, &r) {
		return nil, bad
	}
	return &h, nil
}

func (c *CrossBorderTradeContract) blGrantWrite(m string) protogo.Response {
	r, e := executeBLGrantWrite(m)
	if e != nil {
		return sdk.Error(e.Error())
	}
	return sdk.Success(r)
}
func executeBLGrantWrite(m string) ([]byte, error) {
	var q BLRegulatoryGrantRequest
	if e := decodeRequest(&q); e != nil {
		return nil, e
	}
	admin, e := requireAdminIdentity()
	if e != nil {
		return nil, e
	}
	if validateID(q.OrderID) != nil || validateID(q.IdentityID) != nil || q.ExpectedRevision < 0 || validateReason(q.Reason, m == "RevokeBLRegulatoryAccess") != nil {
		return nil, errors.New(ErrInvalidArgument)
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
		var r BLGrantResult
		if json.Unmarshal(replay, &r) != nil ||
			r.RequestID != q.RequestID ||
			r.IdentityID != q.IdentityID ||
			!validBLGrantReplay(m, &r) ||
			r.Revision-1 != q.ExpectedRevision {
			return nil, errors.New(ErrStateCorrupted)
		}
		current, exists, e := loadBLGrant(q.OrderID, q.IdentityID)
		if e != nil {
			return nil, e
		}
		if !exists || current.Revision < r.Revision {
			return nil, errors.New(ErrStateCorrupted)
		}
		h, e := readBLGrantHistory(q.OrderID, q.IdentityID, r.Revision)
		if e != nil {
			return nil, e
		}
		if h.BLRegulatoryGrant != r.BLRegulatoryGrant || h.RequestID != r.RequestID || h.TxID != r.TxID || h.Action != m || h.Reason != q.Reason {
			return nil, errors.New(ErrStateCorrupted)
		}
		return replay, nil
	}
	o, e := loadOrder(q.OrderID)
	if e != nil {
		return nil, e
	}
	g, exists, e := loadBLGrant(q.OrderID, q.IdentityID)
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
	if rev == math.MaxInt64 {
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
	case "GrantBLRegulatoryAccess":
		if o.Status != OrderStatusConfirmed && o.Status != OrderStatusCompleted {
			return nil, errors.New(ErrInvalidBLStatus)
		}
		if exists && g.Status != BLGrantRevoked {
			return nil, errors.New(ErrInvalidBLGrantStatus)
		}
		target, e := loadIdentityByID(q.IdentityID)
		if e != nil {
			return nil, e
		}
		if !blRegulatoryRole(target.Role) {
			return nil, errors.New(ErrPermissionDenied)
		}
		if e = validateActiveIdentity(target); e != nil {
			return nil, e
		}
		if exists && g.Role != target.Role {
			return nil, errors.New(ErrStateCorrupted)
		}
		g = &BLRegulatoryGrant{OrderID: q.OrderID, IdentityID: q.IdentityID, Role: target.Role, Status: BLGrantActive, Revision: rev + 1, GrantedBy: admin.IdentityID, GrantedAt: tx.Timestamp, UpdatedAt: tx.Timestamp}
	case "RevokeBLRegulatoryAccess":
		if !exists || g.Status != BLGrantActive {
			return nil, errors.New(ErrInvalidBLGrantStatus)
		}
		g.Status = BLGrantRevoked
		g.Revision++
		g.RevokedBy = admin.IdentityID
		g.RevokedAt = tx.Timestamp
		g.RevokedReason = q.Reason
		g.UpdatedAt = tx.Timestamp
	default:
		return nil, errors.New(ErrInvalidMethod)
	}
	r := BLGrantResult{BLRegulatoryGrant: *g, RequestID: q.RequestID, TxID: tx.TxID}
	if !validBLGrantReplay(m, &r) {
		return nil, errors.New(ErrInternal)
	}
	data, e := json.Marshal(r)
	if e != nil {
		return nil, errors.New(ErrJSONEncode)
	}
	field := q.OrderID + ":" + q.IdentityID
	hf := versionField(field, g.Revision)
	if e = blAbsent(KeyBLRegulatoryGrantHistory, hf, ErrStateCorrupted); e != nil {
		return nil, e
	}
	h := BLGrantHistory{BLRegulatoryGrant: *g, Action: m, OldStatus: old, Reason: q.Reason, RequestID: q.RequestID, TxID: tx.TxID}
	if exists {
		e = writeJSONState(KeyBLRegulatoryGrant, field, g)
	} else {
		e = createJSONState(KeyBLRegulatoryGrant, field, g)
	}
	if e != nil {
		return nil, e
	}
	if e = createJSONState(KeyBLRegulatoryGrantHistory, hf, &h); e != nil {
		return nil, e
	}
	if e = createRequestRecord(&OrderRequestRecord{RequestID: ctx.RequestID, CallerID: ctx.CallerID, Method: m, OrderID: q.OrderID, PayloadHash: ctx.PayloadHash, Result: string(data), TxID: tx.TxID, CreatedAt: tx.Timestamp}); e != nil {
		return nil, e
	}
	return data, nil
}

// 监管角色可读取的提单信息摘要
type BLRegulatorySummary struct {
	OrderID          string   `json:"order_id"`
	BLID             string   `json:"bl_id"`
	Version          int64    `json:"version"`
	Status           string   `json:"status"`
	GoodsName        string   `json:"goods_name"`
	Quantity         int64    `json:"quantity"`
	QuantityUnit     string   `json:"quantity_unit"`
	PackageCount     int64    `json:"package_count"`
	PackageType      string   `json:"package_type"`
	GrossWeightGram  int64    `json:"gross_weight_gram"`
	MeasurementCM3   int64    `json:"measurement_cm3"`
	ContainerNumbers []string `json:"container_numbers"`
	SealNumbers      []string `json:"seal_numbers"`
	VesselName       string   `json:"vessel_name"`
	VoyageNo         string   `json:"voyage_no"`
	PortOfLoading    string   `json:"port_of_loading"`
	PortOfDischarge  string   `json:"port_of_discharge"`
	PlaceOfIssue     string   `json:"place_of_issue"`
	OnBoardDate      int64    `json:"on_board_date"`
	IssuedAt         int64    `json:"issued_at"`
	FileHash         string   `json:"file_hash"`
}

func (c *CrossBorderTradeContract) blRegulatoryQuery(m string) protogo.Response {
	r, e := executeBLRegulatoryQuery(m)
	if e != nil {
		return sdk.Error(e.Error())
	}
	return documentQueryResponse(r)
}
func executeBLRegulatoryQuery(m string) (interface{}, error) {
	caller, e := getCallerIdentity()
	if e != nil {
		return nil, e
	}
	if m == "GetBLRegulatoryAccess" {
		var q BLRegulatoryAccessRequest
		if e = decodeRequest(&q); e != nil {
			return nil, e
		}
		if validateID(q.OrderID) != nil || validateID(q.IdentityID) != nil {
			return nil, errors.New(ErrInvalidArgument)
		}
		if caller.Role == RoleAdmin {
			if _, e = requireAdminIdentity(); e != nil {
				return nil, e
			}
		} else if !blRegulatoryRole(caller.Role) || caller.IdentityID != q.IdentityID {
			return nil, errors.New(ErrPermissionDenied)
		}
		g, ok, e := loadBLGrant(q.OrderID, q.IdentityID)
		if e != nil {
			return nil, e
		}
		if !ok {
			return nil, errors.New(ErrBLRegulatoryAccessRequired)
		}
		if caller.Role != RoleAdmin && caller.Role != g.Role {
			return nil, errors.New(ErrPermissionDenied)
		}
		return g, nil
	}
	if m != "GetBLRegulatorySummary" || !blRegulatoryRole(caller.Role) {
		return nil, errors.New(ErrPermissionDenied)
	}
	var q BLRegulatorySummaryRequest
	if e = decodeRequest(&q); e != nil {
		return nil, e
	}
	if validateID(q.OrderID) != nil {
		return nil, errors.New(ErrInvalidArgument)
	}
	g, ok, e := loadBLGrant(q.OrderID, caller.IdentityID)
	if e != nil {
		return nil, e
	}
	if !ok || g.Status != BLGrantActive || g.Role != caller.Role {
		return nil, errors.New(ErrBLRegulatoryAccessRequired)
	}
	o, e := loadOrder(q.OrderID)
	if e != nil {
		return nil, blLinkedError(e)
	}
	c, e := loadOrderBLContext(o)
	if e != nil {
		return nil, e
	}
	v, b := c.Effective, c.BL
	return &BLRegulatorySummary{OrderID: o.OrderID, BLID: b.BLID, Version: v.Version, Status: b.Status, GoodsName: v.GoodsName, Quantity: v.Quantity, QuantityUnit: v.QuantityUnit, PackageCount: v.PackageCount, PackageType: v.PackageType, GrossWeightGram: v.GrossWeightGram, MeasurementCM3: v.MeasurementCM3, ContainerNumbers: v.ContainerNumbers, SealNumbers: v.SealNumbers, VesselName: v.VesselName, VoyageNo: v.VoyageNo, PortOfLoading: v.PortOfLoading, PortOfDischarge: v.PortOfDischarge, PlaceOfIssue: v.PlaceOfIssue, OnBoardDate: v.OnBoardDate, IssuedAt: b.IssuedAt, FileHash: v.FileHash}, nil
}
