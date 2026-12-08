package main

import (
	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
	"encoding/json"
	"errors"
	"reflect"
)

func inspectionReportHash(r InspectionReport) (string, error) { r.DataHash = ""; return hashJSON(r) }
func loadInspection(o *TradeOrder, id string) (*InspectionApplication, error) {
	var a InspectionApplication
	ok, e := readJSONState(KeyInspection, id, &a)
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, errors.New(ErrInspectionNotFound)
	}
	if a.InspectionID != id || a.OrderID != o.OrderID {
		return nil, errors.New(ErrPermissionDenied)
	}
	v, e := tradeContract(o, a.ContractVersion)
	if e != nil {
		return nil, e
	}
	if a.ApplicantID != o.ImporterID || validateID(a.InspectorID) != nil || validateID(a.ShipmentID) != nil || validateID(a.BLID) != nil || a.GoodsName != v.OrderData.GoodsName || a.Quantity != v.OrderData.Quantity || a.QuantityUnit != v.OrderData.QuantityUnit || a.AppliedAt < v.CreatedAt || a.UpdatedAt < a.AppliedAt || validateReason(a.ApplyReason, false) != nil {
		return nil, tradeCorrupted()
	}
	cf := versionField(o.OrderID, a.ContractVersion)
	if e = blRequireIndex(KeyInspectionIndex, cf+":"+id, id); e != nil {
		return nil, e
	}
	pending, has, e := tradeIndex(KeyInspectionPending, cf)
	if e != nil {
		return nil, e
	}
	passed, hasPassed, e := tradeIndex(KeyInspectionPassed, cf)
	if e != nil {
		return nil, e
	}
	if (a.Status == InspectionPassed && (!hasPassed || passed != a.ReportID)) || (a.Status == InspectionPending && hasPassed) {
		return nil, tradeCorrupted()
	}
	switch a.Status {
	case InspectionPending:
		if a.Revision != 1 || a.UpdatedAt != a.AppliedAt || !has || pending != id || a.ReportID != "" || a.WithdrawnAt != 0 || a.WithdrawReason != "" {
			return nil, tradeCorrupted()
		}
	case InspectionWithdrawn:
		if a.Revision != 2 || a.ReportID != "" || a.WithdrawnAt != a.UpdatedAt || validateReason(a.WithdrawReason, true) != nil || pending == id {
			return nil, tradeCorrupted()
		}
	case InspectionPassed, InspectionFailed:
		if a.Revision != 2 || validateID(a.ReportID) != nil || a.WithdrawnAt != 0 || a.WithdrawReason != "" || pending == id {
			return nil, tradeCorrupted()
		}
	default:
		return nil, tradeCorrupted()
	}
	hash, e := hashJSON(a)
	if e != nil {
		return nil, e
	}
	h, e := checkTradeHistory(KeyInspectionHistory, "INSPECTION", id, o.OrderID, a.ContractVersion, a.Revision, a.Status, hash, a.UpdatedAt)
	if e != nil {
		return nil, e
	}
	if h.OldVersion != 0 || h.NewVersion != 0 {
		return nil, tradeCorrupted()
	}
	prev, e := checkTradeHistoryPredecessor(KeyInspectionHistory, h)
	if e != nil {
		return nil, e
	}
	if a.Revision == 2 {
		initial := a
		initial.Status = InspectionPending
		initial.Revision = 1
		initial.UpdatedAt = initial.AppliedAt
		initial.ReportID = ""
		initial.WithdrawnAt = 0
		initial.WithdrawReason = ""
		initialHash, e := hashJSON(initial)
		if e != nil {
			return nil, e
		}
		if prev == nil || prev.Action != "RequestInspection" || prev.OperatorID != a.ApplicantID || prev.OperatorRole != RoleImporter || prev.Timestamp != a.AppliedAt || prev.Reason != a.ApplyReason || prev.RelatedID != "" || prev.NewVersion != 0 || prev.OldVersion != 0 || prev.OldStatus != "" || prev.OldDataHash != "" || prev.NewDataHash != initialHash || h.OldStatus != InspectionPending {
			return nil, tradeCorrupted()
		}
	}
	if a.Status == InspectionPending {
		if h.RelatedID != "" || h.Action != "RequestInspection" || h.OperatorID != a.ApplicantID || h.OperatorRole != RoleImporter || h.Reason != a.ApplyReason {
			return nil, tradeCorrupted()
		}
	} else if a.Status == InspectionWithdrawn {
		if h.Action != "WithdrawInspection" || h.OperatorID != a.ApplicantID || h.OperatorRole != RoleImporter || h.Reason != a.WithdrawReason || h.RelatedID != "" {
			return nil, tradeCorrupted()
		}
	} else {
		m := "ApproveInspection"
		if a.Status == InspectionFailed {
			m = "RejectInspection"
		}
		if h.Action != m || h.OperatorID != a.InspectorID || h.OperatorRole != RoleInspector || h.RelatedID != a.ReportID {
			return nil, tradeCorrupted()
		}
	}
	if e = auditTradeNextSlots(id, a.Revision, KeyInspectionHistory); e != nil {
		return nil, e
	}
	return &a, nil
}
func loadInspectionReport(o *TradeOrder, a *InspectionApplication, b *BillOfLading, s *Shipment) (*InspectionReport, error) {
	if o == nil || a == nil || b == nil || s == nil || s.ContractVersion != a.ContractVersion || b.ContractVersion != a.ContractVersion || s.OrderID != o.OrderID || s.BLID != b.BLID || s.ArrivedAt <= 0 || a.AppliedAt < s.ArrivedAt || (s.Status != ShipmentArrived && s.Status != ShipmentDelivered) {
		return nil, tradeCorrupted()
	}
	var r InspectionReport
	ok, e := readJSONState(KeyInspectionReport, a.ReportID, &r)
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, tradeCorrupted()
	}
	f := r.DocumentFile
	hash, e := inspectionReportHash(r)
	if e != nil {
		return nil, e
	}
	if r.ReportID != a.ReportID || r.InspectionID != a.InspectionID || r.OrderID != o.OrderID || r.ContractVersion != a.ContractVersion || r.ShipmentID != s.ShipmentID || a.ShipmentID != s.ShipmentID || a.BLID != b.BLID || r.BLRef.ID != b.BLID || r.BLRef.Version < 1 || r.BLRef.Version > b.Version || r.InspectorID != a.InspectorID || r.GoodsName != a.GoodsName || r.QuantityUnit != a.QuantityUnit || r.ExpectedQuantity != a.Quantity || r.InspectedQuantity < 0 || r.Result != a.Status || (r.Result != InspectionPassed && r.Result != InspectionFailed) || (r.Result == InspectionPassed && r.InspectedQuantity != a.Quantity) || r.InspectionTime < s.ArrivedAt || r.InspectionTime < a.AppliedAt || r.InspectionTime > r.CreatedAt || r.CreatedAt != a.UpdatedAt || validateText(r.InspectionPlace, MaxTextLength, true) != nil || validateReason(r.Findings, r.Result == InspectionFailed) != nil || normalizeTradePDF(&f, "inspection_reports") != nil || f != r.DocumentFile || hash != r.DataHash || r.TxID == "" {
		return nil, tradeCorrupted()
	}
	v, e := loadBLVersion(b, r.BLRef.Version)
	if e != nil {
		return nil, e
	}
	if tradeBLRef(v) != r.BLRef || v.CreatedAt > r.CreatedAt {
		return nil, tradeCorrupted()
	}
	if e = checkTradeAuthority(o, r.Authority, r.InspectorID, ScopeCargoInspection, r.CreatedAt); e != nil {
		return nil, e
	}
	var h TradeEntityHistory
	ok, e = readJSONState(KeyInspectionHistory, versionField(a.InspectionID, a.Revision), &h)
	if e != nil {
		return nil, e
	}
	if !ok || h.TxID != r.TxID || h.RelatedID != r.ReportID || h.Reason != r.Findings {
		return nil, tradeCorrupted()
	}
	rec, ok, e := loadRequestRecord(h.OperatorID, h.RequestID)
	if e != nil {
		return nil, e
	}
	var reply TradeOperationResult
	if !ok || json.Unmarshal([]byte(rec.Result), &reply) != nil || reply.ReportID != r.ReportID || reply.ReportDataHash != r.DataHash {
		return nil, tradeCorrupted()
	}
	return &r, nil
}

// 查询并校验已通过的检验记录
func loadPassedInspection(o *TradeOrder, b *BillOfLading, s *Shipment) (*InspectionReport, error) {
	if o == nil || b == nil || s == nil {
		return nil, tradeCorrupted()
	}
	id, ok, e := tradeIndex(KeyInspectionPassed, versionField(o.OrderID, o.Version))
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, errors.New(ErrInspectionNotPassed)
	}
	var r InspectionReport
	ok, e = readJSONState(KeyInspectionReport, id, &r)
	if e != nil {
		return nil, e
	}
	if !ok || r.ReportID != id {
		return nil, tradeCorrupted()
	}
	a, e := loadInspection(o, r.InspectionID)
	if e != nil {
		return nil, tradeSpecializedLinked(e)
	}
	if a.Status != InspectionPassed || a.ReportID != id || a.ContractVersion != o.Version {
		return nil, tradeCorrupted()
	}
	report, e := loadInspectionReport(o, a, b, s)
	if e != nil {
		return nil, e
	}
	basis, e := loadBLVersion(b, report.BLRef.Version)
	if e != nil {
		return nil, e
	}
	current, e := loadBLVersion(b, b.Version)
	if e != nil {
		return nil, e
	}
	if !reflect.DeepEqual(basis.ContainerNumbers, current.ContainerNumbers) || !reflect.DeepEqual(basis.SealNumbers, current.SealNumbers) {
		return nil, tradeCorrupted()
	}
	return report, nil
}
func validateBLInspectionFacts(o *TradeOrder, b *BillOfLading, s *Shipment, t BLTransportInput) error {
	r, e := loadPassedInspection(o, b, s)
	if e != nil {
		if e.Error() == ErrInspectionNotPassed {
			return nil
		}
		return e
	}
	v, e := loadBLVersion(b, r.BLRef.Version)
	if e != nil {
		return e
	}
	if !reflect.DeepEqual(v.ContainerNumbers, t.ContainerNumbers) || !reflect.DeepEqual(v.SealNumbers, t.SealNumbers) {
		return errors.New(ErrBLInspectionFactConflict)
	}
	return nil
}
func (c *CrossBorderTradeContract) inspectionWrite(m string) protogo.Response {
	r, e := executeInspectionWrite(m)
	if e != nil {
		return sdk.Error(e.Error())
	}
	return sdk.Success(r)
}
func executeInspectionWrite(m string) ([]byte, error) {
	var q RequestInspectionRequest
	var w WithdrawInspectionRequest
	var v InspectionReviewRequest
	var base TradeRequestBase
	var id string
	var expected int64
	var payload interface{}
	switch m {
	case "RequestInspection":
		if e := decodeRequest(&q); e != nil {
			return nil, e
		}
		base = q.TradeRequestBase
		id = q.InspectionID
		payload = &q
	case "WithdrawInspection":
		if e := decodeRequest(&w); e != nil {
			return nil, e
		}
		base = w.TradeRequestBase
		id = w.InspectionID
		expected = w.ExpectedRevision
		payload = &w
	case "ApproveInspection", "RejectInspection":
		if e := decodeRequest(&v); e != nil {
			return nil, e
		}
		base = v.TradeRequestBase
		id = v.InspectionID
		expected = v.ExpectedRevision
		payload = &v
	default:
		return nil, errors.New(ErrInvalidMethod)
	}
	if validateID(id) != nil {
		return nil, errors.New(ErrInvalidArgument)
	}
	c, e := getCallerIdentity()
	if e != nil {
		return nil, e
	}
	o, e := loadOrder(base.OrderID)
	if e != nil {
		return nil, e
	}
	create := m == "RequestInspection"
	review := m == "ApproveInspection" || m == "RejectInspection"
	var a *InspectionApplication
	if review {
		if e = requireTradeRegulatoryAccess(c, o, ScopeCargoInspection); e != nil {
			return nil, e
		}
		a, e = loadInspection(o, id)
		if e != nil {
			return nil, e
		}
		if a.InspectorID != c.IdentityID {
			return nil, errors.New(ErrPermissionDenied)
		}
	} else {
		if e = requireOrderImporter(c, o); e != nil {
			return nil, e
		}
		if !create {
			a, e = loadInspection(o, id)
			if e != nil {
				return nil, e
			}
		}
	}
	ctx, e := newIdempotencyContext(c, base.RequestID, m, base.OrderID, payload)
	if e != nil {
		return nil, e
	}
	data, yes, e := checkIdempotency(ctx)
	if e != nil {
		return nil, e
	}
	if yes {
		var r TradeOperationResult
		if json.Unmarshal(data, &r) != nil || r.EntityID != id || (!create && r.Revision != expected+1) || (review && r.ReportID != v.ReportID) {
			return nil, tradeCorrupted()
		}
		a, e = loadInspection(o, id)
		if e != nil {
			return nil, tradeSpecializedLinked(e)
		}
		if r.ContractVersion != a.ContractVersion || r.BLID != a.BLID || r.ShipmentID != a.ShipmentID || (create && (q.InspectorID != a.InspectorID || q.ShipmentID != a.ShipmentID)) {
			return nil, tradeCorrupted()
		}
		var h TradeEntityHistory
		ok, e := readJSONState(KeyInspectionHistory, versionField(id, r.Revision), &h)
		if e != nil {
			return nil, e
		}
		if !ok || h.RequestID != base.RequestID || h.TxID != r.TxID || h.Action != m || h.NewDataHash != r.ApplicationDataHash || h.NewStatus != r.Status {
			return nil, tradeCorrupted()
		}
		if review {
			b, e := loadBL(a.BLID)
			if e != nil {
				return nil, e
			}
			s, e := loadOrderShipmentContext(o, b)
			if e != nil {
				return nil, e
			}
			report, e := loadInspectionReport(o, a, b, s)
			if e != nil {
				return nil, e
			}
			f := v.DocumentFile
			if normalizeTradePDF(&f, "inspection_reports") != nil || report.DocumentFile != f || report.DataHash != r.ReportDataHash || report.InspectionTime != v.InspectionTime || report.InspectedQuantity != v.InspectedQuantity || report.InspectionPlace != v.InspectionPlace || report.Findings != v.Findings {
				return nil, tradeCorrupted()
			}
		}
		return data, nil
	}
	if e = tradeCurrent(o, o.Version); e != nil {
		return nil, e
	}
	tx, e := getTransactionInfo()
	if e != nil {
		return nil, e
	}
	if tx.Timestamp < o.UpdatedAt {
		return nil, errors.New(ErrInvalidArgument)
	}
	cf := versionField(o.OrderID, o.Version)
	var oldStatus, oldHash, reason string
	var report *InspectionReport
	if create || review {
		bc, e := loadOrderBLContext(o)
		if e != nil {
			return nil, e
		}
		b := bc.BL
		s, e := loadOrderShipmentContext(o, b)
		if e != nil {
			return nil, e
		}
		if s.Status != ShipmentArrived {
			return nil, errors.New(ErrInvalidShipmentStatus)
		}
		if tx.Timestamp < s.UpdatedAt || tx.Timestamp < b.UpdatedAt {
			return nil, errors.New(ErrInvalidArgument)
		}
		if create {
			if validateID(q.ShipmentID) != nil || validateID(q.InspectorID) != nil || q.ExpectedShipmentRevision < 1 || validateReason(q.Reason, false) != nil {
				return nil, errors.New(ErrInvalidArgument)
			}
			if q.ShipmentID != s.ShipmentID {
				return nil, errors.New(ErrShipmentNotFound)
			}
			if q.ExpectedShipmentRevision != s.Revision {
				return nil, errors.New(ErrRevisionConflict)
			}
			target, e := loadIdentityByID(q.InspectorID)
			if e != nil {
				return nil, e
			}
			if e = requireTradeRegulatoryAccess(target, o, ScopeCargoInspection); e != nil {
				return nil, e
			}
			if e = blAbsent(KeyInspection, id, ErrInspectionAlreadyExists); e != nil {
				return nil, e
			}
			if _, ok, e := tradeIndex(KeyInspectionPassed, cf); e != nil {
				return nil, e
			} else if ok {
				if _, e = loadPassedInspection(o, b, s); e != nil {
					return nil, e
				}
				return nil, errors.New(ErrInspectionAlreadyPassed)
			}
			if _, pendingExists, readErr := tradeIndex(KeyInspectionPending, cf); readErr != nil {
				return nil, readErr
			} else if !pendingExists {
				inspectionIDs, scanErr := readTradeIndexRange(KeyInspectionIndex, cf+":", versionField(o.OrderID, o.Version)+";")
				if scanErr != nil {
					return nil, scanErr
				}
				for _, existingID := range inspectionIDs {
					var existing InspectionApplication
					found, stateErr := readJSONState(KeyInspection, existingID, &existing)
					if stateErr != nil {
						return nil, stateErr
					}
					if !found || existing.InspectionID != existingID || existing.OrderID != o.OrderID || existing.ContractVersion != o.Version {
						return nil, tradeCorrupted()
					}
					if existing.Status == InspectionPending {
						return nil, tradeCorrupted()
					}
				}
			}
			if pid, ok, e := tradeIndex(KeyInspectionPending, cf); e != nil {
				return nil, e
			} else if ok {
				pending, pe := loadInspection(o, pid)
				if pe != nil {
					return nil, tradeSpecializedLinked(pe)
				}
				if pending.ContractVersion != o.Version || pending.Status != InspectionPending || pending.ShipmentID != s.ShipmentID || pending.BLID != b.BLID {
					return nil, tradeCorrupted()
				}
				return nil, errors.New(ErrPendingInspection)
			}
			a = &InspectionApplication{InspectionID: id, OrderID: o.OrderID, ContractVersion: o.Version, ShipmentID: s.ShipmentID, BLID: b.BLID, ApplicantID: c.IdentityID, InspectorID: q.InspectorID, GoodsName: o.GoodsName, Quantity: o.Quantity, QuantityUnit: o.QuantityUnit, Status: InspectionPending, Revision: 1, ApplyReason: q.Reason, AppliedAt: tx.Timestamp, UpdatedAt: tx.Timestamp}
			reason = q.Reason
		} else {
			if a.ContractVersion != o.Version || a.ShipmentID != s.ShipmentID || a.BLID != b.BLID {
				return nil, tradeCorrupted()
			}
			if a.Status != InspectionPending {
				return nil, errors.New(ErrInvalidInspectionStatus)
			}
			if a.Revision != expected || v.ExpectedBLRevision != b.Revision {
				return nil, errors.New(ErrRevisionConflict)
			}
			if validateID(v.ReportID) != nil || v.InspectedQuantity < 0 || v.InspectionTime < s.ArrivedAt || v.InspectionTime < a.AppliedAt || v.InspectionTime > tx.Timestamp || validateText(v.InspectionPlace, MaxTextLength, true) != nil || validateReason(v.Findings, m == "RejectInspection") != nil {
				return nil, errors.New(ErrInvalidArgument)
			}
			if m == "ApproveInspection" && v.InspectedQuantity != o.Quantity {
				return nil, errors.New(ErrInspectionQuantityMismatch)
			}
			if e = blAbsent(KeyInspectionReport, v.ReportID, ErrInspectionReportAlreadyExists); e != nil {
				return nil, e
			}
			if e = blAbsent(KeyInspectionPassed, cf, ErrStateCorrupted); e != nil {
				return nil, e
			}
			f := v.DocumentFile
			if e = normalizeTradePDF(&f, "inspection_reports"); e != nil {
				return nil, e
			}
			auth, e := tradeAuthority(c, o, ScopeCargoInspection, tx.Timestamp)
			if e != nil {
				return nil, e
			}
			oldStatus = a.Status
			oldHash, e = hashJSON(*a)
			if e != nil {
				return nil, e
			}
			a.Status = InspectionPassed
			if m == "RejectInspection" {
				a.Status = InspectionFailed
			}
			a.Revision++
			a.ReportID = v.ReportID
			a.UpdatedAt = tx.Timestamp
			reason = v.Findings
			report = &InspectionReport{ReportID: v.ReportID, InspectionID: id, OrderID: o.OrderID, ContractVersion: o.Version, ShipmentID: s.ShipmentID, BLRef: tradeBLRef(bc.Effective), InspectorID: c.IdentityID, Authority: auth, GoodsName: o.GoodsName, ExpectedQuantity: o.Quantity, InspectedQuantity: v.InspectedQuantity, QuantityUnit: o.QuantityUnit, Result: a.Status, InspectionTime: v.InspectionTime, InspectionPlace: v.InspectionPlace, Findings: v.Findings, DocumentFile: f, CreatedAt: tx.Timestamp, TxID: tx.TxID}
			report.DataHash, e = inspectionReportHash(*report)
			if e != nil {
				return nil, e
			}
		}
	} else {
		if a.ContractVersion != o.Version {
			return nil, errors.New(ErrVersionConflict)
		}
		if a.Status != InspectionPending {
			return nil, errors.New(ErrInvalidInspectionStatus)
		}
		if a.Revision != expected {
			return nil, errors.New(ErrRevisionConflict)
		}
		if validateReason(w.Reason, true) != nil || tx.Timestamp < a.UpdatedAt {
			return nil, errors.New(ErrInvalidArgument)
		}
		oldStatus = a.Status
		oldHash, e = hashJSON(*a)
		if e != nil {
			return nil, e
		}
		a.Status = InspectionWithdrawn
		a.Revision++
		a.WithdrawReason = w.Reason
		a.WithdrawnAt = tx.Timestamp
		a.UpdatedAt = tx.Timestamp
		reason = w.Reason
	}
	hash, e := hashJSON(*a)
	if e != nil {
		return nil, e
	}
	if e = blAbsent(KeyInspectionHistory, versionField(id, a.Revision), ErrStateCorrupted); e != nil {
		return nil, e
	}
	if create {
		if e = blAbsent(KeyInspectionIndex, cf+":"+id, ErrStateCorrupted); e != nil {
			return nil, e
		}
		if e = createJSONState(KeyInspection, id, a); e != nil {
			return nil, e
		}
		if e = createJSONState(KeyInspectionPending, cf, id); e != nil {
			return nil, e
		}
		if e = createJSONState(KeyInspectionIndex, cf+":"+id, id); e != nil {
			return nil, e
		}
	} else {
		if e = writeJSONState(KeyInspection, id, a); e != nil {
			return nil, e
		}
		if e = deleteState(KeyInspectionPending, cf); e != nil {
			return nil, e
		}
	}
	if report != nil {
		if e = createJSONState(KeyInspectionReport, report.ReportID, report); e != nil {
			return nil, e
		}
		if a.Status == InspectionPassed {
			if e = createJSONState(KeyInspectionPassed, cf, report.ReportID); e != nil {
				return nil, e
			}
		}
	}
	if e = tradeHistory(KeyInspectionHistory, "INSPECTION", id, o, a.ContractVersion, a.Revision, 0, 0, oldStatus, a.Status, oldHash, hash, a.ReportID, reason, c, ctx, tx); e != nil {
		return nil, e
	}
	r := TradeOperationResult{OrderID: o.OrderID, ContractVersion: a.ContractVersion, EntityType: "INSPECTION", EntityID: id, Status: a.Status, Revision: a.Revision, ApplicationID: id, ApplicationStatus: a.Status, ApplicationRevision: a.Revision, ApplicationDataHash: hash, ReportID: a.ReportID, BLID: a.BLID, ShipmentID: a.ShipmentID, RequestID: ctx.RequestID, TxID: tx.TxID}
	if report != nil {
		r.ReportDataHash = report.DataHash
	}
	return saveTradeResult(r, ctx, tx)
}
