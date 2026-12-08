package main

import (
	"encoding/json"
	"errors"
	"strings"
)

// 审计运输历史的完整性
func auditShipmentHistory(s *Shipment, b *BillOfLading) error {
	if s == nil || b == nil || tradeNext(s.Revision) != nil || s.EventCount != s.Revision {
		return tradeCorrupted()
	}
	var prev *ShipmentEvent
	var dep, arr, del int64
	for n := int64(1); n <= s.EventCount; n++ {
		h, e := loadShipmentEvent(s, b, n)
		if e != nil {
			return e
		}
		if prev != nil && (prev.NewStatus != h.OldStatus || prev.EventTime > h.EventTime || prev.Timestamp > h.Timestamp || prev.BLRef.Version > h.BLRef.Version || h.EventType == "REMARK" && prev.Location != h.Location) {
			return tradeCorrupted()
		}
		switch h.EventType {
		case "DEPARTURE", "ARRIVAL":
			var seq int64
			ok, e := readJSONState(KeyShipmentMilestone, s.ShipmentID+":"+h.EventType, &seq)
			if e != nil {
				return e
			}
			if !ok || seq != n {
				return tradeCorrupted()
			}
			if h.EventType == "DEPARTURE" {
				dep = h.EventTime
			} else {
				arr = h.EventTime
			}
		case "DELIVERY":
			del = h.EventTime
		}
		prev = h
	}
	if prev == nil || prev.NewStatus != s.Status || prev.EventTime != s.LastEventAt || prev.Timestamp != s.UpdatedAt || prev.Location != s.LastLocation || dep != s.DepartedAt || arr != s.ArrivedAt || del != s.DeliveredAt {
		return tradeCorrupted()
	}
	return blAbsent(KeyShipmentEvent, versionField(s.ShipmentID, s.Revision+1), ErrStateCorrupted)
}

// 交易申请历史审计数据
type tradeApplicationAudit struct {
	key, kind, prefix, id, logical, applicant, applicantRole, reviewer, reviewerRole string
	cv, revision, base, approved, created, submitted                                 int64
	applyReason                                                                      string
}

func auditTradeApplication(o *TradeOrder, a tradeApplicationAudit) error {
	if o == nil || tradeNext(a.revision) != nil {
		return tradeCorrupted()
	}
	var prev *TradeEntityHistory
	var submitted int64
	for n := int64(1); n <= a.revision; n++ {
		var raw TradeEntityHistory
		ok, e := readJSONState(a.key, versionField(a.id, n), &raw)
		if e != nil {
			return e
		}
		if !ok || raw.Timestamp <= 0 || raw.Timestamp < a.created || validatePDFHash(raw.NewDataHash) != nil {
			return tradeCorrupted()
		}
		h, e := checkTradeHistory(a.key, a.kind, a.id, o.OrderID, a.cv, n, raw.NewStatus, raw.NewDataHash, raw.Timestamp)
		if e != nil {
			return e
		}
		if h.RelatedID != a.logical || h.OldVersion != 0 {
			return tradeCorrupted()
		}
		if prev == nil {
			if h.Action != "Create"+a.prefix+"Application" || h.OldStatus != "" || h.OldDataHash != "" || h.Timestamp != a.created {
				return tradeCorrupted()
			}
		} else if h.OldStatus != prev.NewStatus || h.OldDataHash != prev.NewDataHash || h.Timestamp < prev.Timestamp || prev.NewVersion != 0 {
			return tradeCorrupted()
		}
		actor, role := a.applicant, a.applicantRole
		var status string
		var version int64
		switch h.Action {
		case "Create" + a.prefix + "Application":
			if n != 1 || h.Reason != a.applyReason {
				return tradeCorrupted()
			}
			status = TradeApplicationDraft
		case "Update" + a.prefix + "ApplicationDraft":
			if h.OldStatus != TradeApplicationDraft || h.Reason != "" {
				return tradeCorrupted()
			}
			status = TradeApplicationDraft
		case "Submit" + a.prefix + "Application":
			if h.OldStatus != TradeApplicationDraft || h.Reason != "" || submitted != 0 {
				return tradeCorrupted()
			}
			submitted = h.Timestamp
			status = TradeApplicationPending
		case "Withdraw" + a.prefix + "Application":
			if (h.OldStatus != TradeApplicationDraft && h.OldStatus != TradeApplicationPending) || validateReason(h.Reason, true) != nil {
				return tradeCorrupted()
			}
			status = TradeApplicationWithdrawn
		case "Approve" + a.prefix + "Application", "Reject" + a.prefix + "Application":
			if h.OldStatus != TradeApplicationPending {
				return tradeCorrupted()
			}
			actor, role = a.reviewer, a.reviewerRole
			status = TradeApplicationRejected
			if h.Action == "Approve"+a.prefix+"Application" {
				status = TradeApplicationApproved
				version = a.approved
				if version < 1 || version != a.base+1 {
					return tradeCorrupted()
				}
			} else if validateReason(h.Reason, true) != nil {
				return tradeCorrupted()
			}
		default:
			return tradeCorrupted()
		}
		if h.OperatorID != actor || h.OperatorRole != role || h.NewStatus != status || h.NewVersion != version {
			return tradeCorrupted()
		}
		rec, ok, e := loadRequestRecord(h.OperatorID, h.RequestID)
		if e != nil {
			return e
		}
		var r TradeOperationResult
		want := a.base
		if version > 0 {
			want = version
		}
		if !ok || json.Unmarshal([]byte(rec.Result), &r) != nil || r.EntityID != a.logical || r.Version != want {
			return tradeCorrupted()
		}
		if e = auditApplicationReceiptBasis(o, a, h, &r); e != nil {
			return e
		}
		prev = h
	}
	if submitted != a.submitted {
		return tradeCorrupted()
	}
	return blAbsent(a.key, versionField(a.id, a.revision+1), ErrStateCorrupted)
}

func validTradeAuditPrefix(id string) bool {
	if id == "" {
		return false
	}
	for _, part := range strings.Split(id, ":") {
		if validateID(part) != nil {
			return false
		}
	}
	return true
}

func auditTradeNextSlots(id string, revision int64, keys ...string) error {
	if !validTradeAuditPrefix(id) || tradeNext(revision) != nil {
		return tradeCorrupted()
	}
	start := versionField(id, revision+1)
	end := id + ";"
	for _, key := range keys {
		it, err := newLogicalIterator(key, start, end)
		if err != nil {
			return errors.New(ErrStateRead)
		}
		found := false
		for it.HasNext() {
			k, field, _, nextErr := it.Next()
			if nextErr != nil {
				_, _ = it.Close()
				return logicalIteratorReadError(nextErr)
			}
			if k != key || !strings.HasPrefix(field, id+":") {
				_, _ = it.Close()
				return tradeCorrupted()
			}
			found = true
			break
		}
		closed, closeErr := it.Close()
		if closeErr != nil || !closed {
			return errors.New(ErrStateRead)
		}
		if found {
			return tradeCorrupted()
		}
	}
	return nil
}

// 校验申请回执对应的正式版本
func auditApplicationReceiptBasis(o *TradeOrder, a tradeApplicationAudit, h *TradeEntityHistory, r *TradeOperationResult) error {
	if r.Version == 0 {
		return nil
	}
	field := versionField(a.logical, r.Version)
	if a.prefix == "Origin" {
		c, e := loadOriginMaster(o, a.cv)
		if e != nil {
			return tradeSpecializedLinked(e)
		}
		if c.OriginID != a.logical || c.Version < r.Version || c.DocumentID != r.DocumentID {
			return tradeCorrupted()
		}
		var v OriginVersion
		ok, e := readJSONState(KeyOriginVersion, field, &v)
		if e != nil {
			return e
		}
		hash, e := originVersionHash(v)
		if e != nil {
			return e
		}
		if !ok || v.OriginID != a.logical || v.OrderID != o.OrderID || v.ContractVersion != a.cv || v.Version != r.Version || v.DocumentID != r.DocumentID || v.DataHash != hash || hash != r.EntityDataHash || v.CreatedAt > h.Timestamp || (h.NewStatus == TradeApplicationApproved && (v.ApplicationID != a.id || v.CreatedAt != h.Timestamp || v.TxID != h.TxID)) {
			return tradeCorrupted()
		}
	} else if a.prefix == "Customs" {
		c, e := loadCustomsMaster(o, a.cv)
		if e != nil {
			return tradeSpecializedLinked(e)
		}
		if c.DeclarationID != a.logical || c.Version < r.Version || c.DocumentID != r.DocumentID {
			return tradeCorrupted()
		}
		var v CustomsVersion
		ok, e := readJSONState(KeyCustomsVersion, field, &v)
		if e != nil {
			return e
		}
		hash, e := customsVersionHash(v)
		if e != nil {
			return e
		}
		if !ok || v.DeclarationID != a.logical || v.OrderID != o.OrderID || v.ContractVersion != a.cv || v.Version != r.Version || v.DocumentID != r.DocumentID || v.DataHash != hash || hash != r.EntityDataHash || v.CreatedAt > h.Timestamp || (h.NewStatus == TradeApplicationApproved && (v.ApplicationID != a.id || v.CreatedAt != h.Timestamp || v.TxID != h.TxID)) {
			return tradeCorrupted()
		}
	} else {
		return tradeCorrupted()
	}
	return nil
}
