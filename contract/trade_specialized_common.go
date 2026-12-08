package main

import (
	"encoding/json"
	"errors"
	"math"
)

func tradeCorrupted() error { return errors.New(ErrStateCorrupted) }
func tradeContract(o *TradeOrder, version int64) (*OrderVersion, error) {
	if o == nil || version < 1 || version > o.Version {
		return nil, tradeCorrupted()
	}
	v, e := loadOrderVersion(o.OrderID, version)
	if e != nil {
		return nil, blLinkedError(e)
	}
	if e = validateOrderVersionRecord(o, v, version); e != nil {
		return nil, e
	}
	return v, nil
}
func tradeCurrent(o *TradeOrder, version int64) error {
	if e := requireOrderStatus(o, OrderStatusConfirmed); e != nil {
		return e
	}
	if version != o.Version {
		return errors.New(ErrVersionConflict)
	}
	return validateCurrentOrderVersion(o)
}
func tradeAuthority(c *Identity, o *TradeOrder, scope string, at int64) (RegulatoryAuthorityRef, error) {
	if e := requireTradeRegulatoryAccess(c, o, scope); e != nil {
		return RegulatoryAuthorityRef{}, e
	}
	g, _, e := loadTradeRegulatoryGrant(o.OrderID, c.IdentityID, scope)
	if e != nil {
		return RegulatoryAuthorityRef{}, e
	}
	if g.GrantedAt > at {
		return RegulatoryAuthorityRef{}, errors.New(ErrInvalidArgument)
	}
	return RegulatoryAuthorityRef{IdentityID: c.IdentityID, Scope: scope, GrantRevision: g.Revision}, nil
}
func checkTradeAuthority(o *TradeOrder, a RegulatoryAuthorityRef, who, scope string, at int64) error {
	if a.IdentityID != who || a.Scope != scope || a.GrantRevision < 1 || a.GrantRevision%2 != 1 {
		return tradeCorrupted()
	}
	g, ok, e := loadTradeRegulatoryGrant(o.OrderID, who, scope)
	if e != nil {
		return e
	}
	if !ok || g.Revision < a.GrantRevision {
		return tradeCorrupted()
	}
	h, e := readTradeGrantHistory(o.OrderID, who, scope, a.GrantRevision)
	if e != nil {
		return e
	}
	if h.Status != TradeGrantActive || h.GrantedAt > at {
		return tradeCorrupted()
	}
	if g.Revision > a.GrantRevision {
		n, e := readTradeGrantHistory(o.OrderID, who, scope, a.GrantRevision+1)
		if e != nil {
			return e
		}
		if n.RevokedAt < at {
			return tradeCorrupted()
		}
	}
	return nil
}
func tradeIndex(key, field string) (string, bool, error) {
	var id string
	ok, e := readJSONState(key, field, &id)
	if e != nil {
		return "", false, e
	}
	if ok && validateID(id) != nil {
		return "", false, tradeCorrupted()
	}
	return id, ok, nil
}
func tradeNext(n int64) error {
	if n < 1 || n >= math.MaxInt64-1 {
		return tradeCorrupted()
	}
	return nil
}
func tradeHistory(key, entityType, id string, o *TradeOrder, version, revision, oldVersion, newVersion int64, oldStatus, newStatus, oldHash, newHash, related, reason string, c *Identity, ctx *IdempotencyContext, tx *TransactionInfo) error {
	h := TradeEntityHistory{EntityType: entityType, EntityID: id, OrderID: o.OrderID, ContractVersion: version, Revision: revision, Action: ctx.Method, OldStatus: oldStatus, NewStatus: newStatus, OldVersion: oldVersion, NewVersion: newVersion, OldDataHash: oldHash, NewDataHash: newHash, RelatedID: related, OperatorID: c.IdentityID, OperatorRole: c.Role, Reason: reason, RequestID: ctx.RequestID, TxID: tx.TxID, Timestamp: tx.Timestamp}
	return createJSONState(key, versionField(id, revision), &h)
}
func checkTradeHistory(key, entityType, id, order string, cv, rev int64, status, hash string, at int64) (*TradeEntityHistory, error) {
	var h TradeEntityHistory
	ok, e := readJSONState(key, versionField(id, rev), &h)
	if e != nil {
		return nil, e
	}
	if !ok || h.EntityType != entityType || h.EntityID != id || h.OrderID != order || h.ContractVersion != cv || h.Revision != rev || h.NewStatus != status || h.NewDataHash != hash || h.Timestamp != at || validateID(h.OperatorID) != nil || validateID(h.RequestID) != nil || h.TxID == "" || validateReason(h.Reason, false) != nil {
		return nil, tradeCorrupted()
	}
	rec, ok, e := loadRequestRecord(h.OperatorID, h.RequestID)
	if e != nil {
		return nil, e
	}
	if !ok || rec.Method != h.Action || rec.OrderID != order || rec.TxID != h.TxID || rec.CreatedAt != at || validatePDFHash(rec.PayloadHash) != nil {
		return nil, tradeCorrupted()
	}
	var r TradeOperationResult
	if json.Unmarshal([]byte(rec.Result), &r) != nil || !validTradeReplay(h.Action, &r) || r.OrderID != order || r.ContractVersion != cv || r.RequestID != h.RequestID || r.TxID != h.TxID || (r.ApplicationID != id && r.EntityID != id) {
		return nil, tradeCorrupted()
	}
	if (entityType == "ORIGIN" || entityType == "ORIGIN_APPLICATION") && !originMethod(h.Action) || entityType == "INSPECTION" && !inspectionMethod(h.Action) || (entityType == "CUSTOMS" || entityType == "CUSTOMS_APPLICATION") && !customsMethod(h.Action) && h.Action != "ReleaseCustoms" {
		return nil, tradeCorrupted()
	}
	if entityType == "ORIGIN" || entityType == "CUSTOMS" {
		if r.EntityID != id || r.Revision != rev || r.Status != status || r.EntityDataHash != hash {
			return nil, tradeCorrupted()
		}
	} else {
		if r.ApplicationID != id || r.ApplicationRevision != rev || r.ApplicationStatus != status || r.ApplicationDataHash != hash {
			return nil, tradeCorrupted()
		}
	}
	return &h, nil
}

// 校验贸易历史记录的前序记录
func checkTradeHistoryPredecessor(key string, h *TradeEntityHistory) (*TradeEntityHistory, error) {
	if h == nil || h.Revision < 1 {
		return nil, tradeCorrupted()
	}
	if h.Revision == 1 {
		if h.OldStatus != "" || h.OldDataHash != "" || h.OldVersion != 0 {
			return nil, tradeCorrupted()
		}
		return nil, nil
	}
	var prev TradeEntityHistory
	ok, e := readJSONState(key, versionField(h.EntityID, h.Revision-1), &prev)
	if e != nil {
		return nil, e
	}
	if !ok || prev.Timestamp <= 0 || prev.Timestamp > h.Timestamp || prev.NewStatus != h.OldStatus || prev.NewDataHash != h.OldDataHash || prev.NewVersion != h.OldVersion {
		return nil, tradeCorrupted()
	}
	return checkTradeHistory(key, h.EntityType, h.EntityID, h.OrderID, h.ContractVersion, h.Revision-1, h.OldStatus, h.OldDataHash, prev.Timestamp)
}

func saveTradeResult(r TradeOperationResult, ctx *IdempotencyContext, tx *TransactionInfo) ([]byte, error) {
	if !validTradeReplay(ctx.Method, &r) {
		return nil, errors.New(ErrInternal)
	}
	data, e := json.Marshal(r)
	if e != nil {
		return nil, e
	}
	e = createRequestRecord(&OrderRequestRecord{RequestID: ctx.RequestID, CallerID: ctx.CallerID, Method: ctx.Method, OrderID: ctx.OrderID, PayloadHash: ctx.PayloadHash, Result: string(data), TxID: tx.TxID, CreatedAt: tx.Timestamp})
	if e != nil {
		return nil, e
	}
	return data, nil
}
func inspectionMethod(m string) bool {
	switch m {
	case "RequestInspection", "WithdrawInspection", "ApproveInspection", "RejectInspection":
		return true
	}
	return false
}
func originMethod(m string) bool {
	switch m {
	case "CreateOriginApplication", "UpdateOriginApplicationDraft", "SubmitOriginApplication", "WithdrawOriginApplication", "ApproveOriginApplication", "RejectOriginApplication":
		return true
	}
	return false
}
func validInspectionOriginReplay(m string, r *TradeOperationResult) bool {
	if r == nil || validateID(r.EntityID) != nil || validateID(r.ApplicationID) != nil || r.ContractVersion < 1 || validatePDFHash(r.ApplicationDataHash) != nil || r.ApplicationRevision < 1 || r.EventID != "" || r.EventDataHash != "" || r.ReleaseID != "" || r.DeliveryID != "" || r.BLStatus != "" || r.BLRevision != 0 || r.ShipmentRevision != 0 || r.ShipmentStatus != "" {
		return false
	}
	if inspectionMethod(m) {
		if r.EntityType != "INSPECTION" || r.EntityID != r.ApplicationID || r.Status != r.ApplicationStatus || r.Revision != r.ApplicationRevision || r.Version != 0 || r.EntityDataHash != "" || r.DocumentID != "" || validateID(r.ShipmentID) != nil || validateID(r.BLID) != nil {
			return false
		}
		switch m {
		case "RequestInspection":
			return r.Revision == 1 && r.Status == InspectionPending && r.ReportID == "" && r.ReportDataHash == ""
		case "WithdrawInspection":
			return r.Revision == 2 && r.Status == InspectionWithdrawn && r.ReportID == "" && r.ReportDataHash == ""
		case "ApproveInspection":
			return r.Revision == 2 && r.Status == InspectionPassed && validateID(r.ReportID) == nil && validatePDFHash(r.ReportDataHash) == nil
		case "RejectInspection":
			return r.Revision == 2 && r.Status == InspectionFailed && validateID(r.ReportID) == nil && validatePDFHash(r.ReportDataHash) == nil
		}
	}
	if !originMethod(m) || r.EntityType != "ORIGIN" || r.ReportID != "" || r.ReportDataHash != "" || r.BLID != "" || r.ShipmentID != "" || r.Version != r.Revision {
		return false
	}
	if r.Version == 0 {
		if r.DocumentID != "" || r.Status != "" || r.EntityDataHash != "" {
			return false
		}
	} else if r.Version < 1 || validateID(r.DocumentID) != nil || r.Status != OriginIssued || validatePDFHash(r.EntityDataHash) != nil {
		return false
	}
	switch m {
	case "CreateOriginApplication":
		return r.ApplicationRevision == 1 && r.ApplicationStatus == TradeApplicationDraft
	case "UpdateOriginApplicationDraft":
		return r.ApplicationRevision >= 2 && r.ApplicationStatus == TradeApplicationDraft
	case "SubmitOriginApplication":
		return r.ApplicationRevision >= 2 && r.ApplicationStatus == TradeApplicationPending
	case "WithdrawOriginApplication":
		return r.ApplicationRevision >= 2 && r.ApplicationStatus == TradeApplicationWithdrawn
	case "RejectOriginApplication":
		return r.ApplicationRevision >= 3 && r.ApplicationStatus == TradeApplicationRejected
	case "ApproveOriginApplication":
		return r.ApplicationRevision >= 3 && r.ApplicationStatus == TradeApplicationApproved && r.Version >= 1
	}
	return false
}

// 校验贸易索引值
func requireTradeIndexValue(key, field, expected string) error {
	var value string
	ok, e := readJSONState(key, field, &value)
	if e != nil {
		return e
	}
	if !ok || value != expected {
		return tradeCorrupted()
	}
	return nil
}
func tradeSpecializedLinked(e error) error {
	if e != nil {
		switch e.Error() {
		case ErrCustomsNotFound, ErrCustomsApplicationNotFound, ErrOriginNotFound, ErrOriginApplicationNotFound, ErrInspectionNotFound, ErrShipmentNotFound:
			return tradeCorrupted()
		}
	}
	return blLinkedError(e)
}
