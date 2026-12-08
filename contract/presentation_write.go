package main

import (
	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
	"encoding/json"
	"reflect"
)

func (c *CrossBorderTradeContract) presentationWrite(m string) protogo.Response {
	r, e := executePresentationWrite(m)
	if e != nil {
		return sdk.Error(e.Error())
	}
	return sdk.Success(r)
}
func executePresentationWrite(m string) ([]byte, error) {
	var base PresentationRequestBase
	var expected int64
	var d *PresentationDraftInput
	var basis PresentationExpectedBasis
	var reason, settlementID string
	var payload interface{}
	switch m {
	case "CreateLCPresentation":
		var q CreateLCPresentationRequest
		if e := decodeRequest(&q); e != nil {
			return nil, e
		}
		base = q.PresentationRequestBase
		d = &q.PresentationDraftInput
		payload = &q
	case "UpdateLCPresentationDraft":
		var q UpdateLCPresentationDraftRequest
		if e := decodeRequest(&q); e != nil {
			return nil, e
		}
		base = q.PresentationRequestBase
		expected = q.ExpectedRevision
		d = &q.PresentationDraftInput
		payload = &q
	case "SubmitLCPresentation":
		var q SubmitLCPresentationRequest
		if e := decodeRequest(&q); e != nil {
			return nil, e
		}
		base = q.PresentationRequestBase
		expected = q.ExpectedRevision
		basis = q.PresentationExpectedBasis
		payload = &q
	case "ApproveLCPresentation":
		var q ApproveLCPresentationRequest
		if e := decodeRequest(&q); e != nil {
			return nil, e
		}
		base = q.PresentationRequestBase
		expected = q.ExpectedRevision
		basis = q.PresentationExpectedBasis
		reason = q.Reason
		settlementID = q.SettlementID
		payload = &q
		if validateID(settlementID) != nil {
			return nil, presentationErr(ErrInvalidArgument)
		}
	case "WithdrawLCPresentation", "RejectLCPresentation":
		var q PresentationReviewRequest
		if e := decodeRequest(&q); e != nil {
			return nil, e
		}
		base = q.PresentationRequestBase
		expected = q.ExpectedRevision
		reason = q.Reason
		payload = &q
	default:
		return nil, presentationErr(ErrInvalidMethod)
	}
	create := m == "CreateLCPresentation"
	if validateID(base.PresentationID) != nil || base.ContractVersion < 1 || (!create && expected < 1) || validateReason(reason, m == "RejectLCPresentation") != nil {
		return nil, presentationErr(ErrInvalidArgument)
	}
	if d != nil {
		if validateID(d.LCID) != nil || validateID(d.BLID) != nil || d.LCVersion < 1 || d.BLVersion < 1 || validateReason(d.Remarks, false) != nil {
			return nil, presentationErr(ErrInvalidArgument)
		}
		normalizePresentationDraft(d)
	}
	caller, e := getCallerIdentity()
	if e != nil {
		return nil, e
	}
	o, e := loadOrder(base.OrderID)
	if e != nil {
		return nil, e
	}
	if m == "RejectLCPresentation" || m == "ApproveLCPresentation" {
		e = requireOrderBank(caller, o)
	} else {
		e = requireOrderExporter(caller, o)
	}
	if e != nil {
		return nil, e
	}
	ctx, e := newIdempotencyContext(caller, base.RequestID, m, base.OrderID, payload)
	if e != nil {
		return nil, e
	}
	data, replay, e := checkIdempotency(ctx)
	if e != nil {
		return nil, e
	}
	if replay {
		var r PresentationOperationResult
		if json.Unmarshal(data, &r) != nil || r.PresentationID != base.PresentationID || r.ContractVersion != base.ContractVersion || (create && r.Revision != 1) || (!create && r.Revision != expected+1) {
			return nil, tradeCorrupted()
		}
		a, e := loadLCPresentation(o, base.PresentationID)
		if e != nil {
			if e.Error() == ErrPresentationNotFound || e.Error() == ErrPermissionDenied {
				return nil, tradeCorrupted()
			}
			return nil, e
		}
		if a.Revision < r.Revision || (m == "ApproveLCPresentation" && r.SettlementID != settlementID) {
			return nil, tradeCorrupted()
		}
		var h LCPresentationHistory
		ok, e := readJSONState(KeyLCPresentationHistory, versionField(a.PresentationID, r.Revision), &h)
		if e != nil {
			return nil, e
		}
		if !ok || h.Action != m || h.RequestID != base.RequestID || h.TxID != r.TxID || h.NewDataHash != r.DataHash {
			return nil, tradeCorrupted()
		}
		return data, nil
	}
	if e = tradeCurrent(o, base.ContractVersion); e != nil {
		return nil, e
	}
	tx, e := getTransactionInfo()
	if e != nil {
		return nil, e
	}
	if tx.Timestamp < o.UpdatedAt {
		return nil, presentationErr(ErrInvalidPresentationTime)
	}
	var a *LCPresentation
	var old LCPresentation
	var oldHash string
	if create {
		if e = blAbsent(KeyLCPresentation, base.PresentationID, ErrPresentationAlreadyExists); e != nil {
			return nil, e
		}
		pending, e := loadPendingPresentation(o)
		if e != nil {
			return nil, e
		}
		if pending != nil {
			return nil, presentationErr(ErrPendingPresentation)
		}
		a = &LCPresentation{PresentationID: base.PresentationID, OrderID: o.OrderID, ContractVersion: o.Version, ApplicantID: o.ExporterID, ImporterID: o.ImporterID, BankID: o.BankID, CreatedAt: tx.Timestamp}
	} else {
		a, e = loadLCPresentation(o, base.PresentationID)
		if e != nil {
			return nil, e
		}
		if a.Revision != expected {
			return nil, presentationErr(ErrRevisionConflict)
		}
		if tx.Timestamp < a.UpdatedAt {
			return nil, presentationErr(ErrInvalidPresentationTime)
		}
		old = *a
		oldHash, e = hashJSON(a)
		if e != nil {
			return nil, e
		}
	}
	next, ok := presentationTransition(m, a.Status)
	if !ok {
		return nil, presentationErr(ErrInvalidPresentationStatus)
	}
	if !create && tradeNext(a.Revision) != nil {
		return nil, tradeCorrupted()
	}
	var s *LCPresentationSnapshot
	var receipt *SettlementReceipt
	if d != nil || m == "SubmitLCPresentation" {
		b, e := loadOrderBLContext(o)
		if e != nil {
			return nil, e
		}
		if e = ensurePresentationNotSettled(o, b.LC.LCID); e != nil {
			return nil, e
		}
		if tx.Timestamp < b.LC.UpdatedAt || tx.Timestamp < b.BL.UpdatedAt {
			return nil, presentationErr(ErrInvalidPresentationTime)
		}
		if d != nil {
			if d.LCID != b.LC.LCID || d.LCVersion != b.CurrentLCVersion.Version || d.BLID != b.BL.BLID || d.BLVersion != b.Effective.Version {
				return nil, presentationErr(ErrPresentationBasisStale)
			}
			if create {
				if _, e = validatePresentationTime(b.CurrentLCVersion, b.Effective, tx.Timestamp); e != nil {
					return nil, e
				}
			}
			docs, invoice, e := buildPresentationDocuments(o, b, d.Documents, d.Invoice, tx.Timestamp)
			if e != nil {
				return nil, e
			}
			a.LCID = d.LCID
			a.LCVersion = d.LCVersion
			a.LCBasisHash = b.CurrentLCVersion.DataHash
			a.BLID = d.BLID
			a.BLVersion = d.BLVersion
			a.BLBasisHash = b.Effective.DataHash
			a.Documents = docs
			a.Invoice = invoice
			a.Remarks = d.Remarks
			if !create && reflect.DeepEqual(old, *a) {
				return nil, presentationErr(ErrPresentationDataUnchanged)
			}
		}
		if m == "SubmitLCPresentation" {
			if basis.ExpectedOrderRevision != o.Revision || basis.ExpectedLCRevision != b.LC.Revision || basis.ExpectedBLRevision != b.BL.Revision {
				return nil, presentationErr(ErrRevisionConflict)
			}
			deadline, e := requirePresentationEligibility(o, a, b, tx.Timestamp)
			if e != nil {
				return nil, e
			}
			cv, e := tradeContract(o, o.Version)
			if e != nil {
				return nil, e
			}
			s = &LCPresentationSnapshot{PresentationID: a.PresentationID, OrderID: o.OrderID, ContractVersion: o.Version, ContractDataHash: cv.OrderDataHash, LCID: a.LCID, LCVersion: a.LCVersion, LCDataHash: a.LCBasisHash, BLID: a.BLID, BLVersion: a.BLVersion, BLDataHash: a.BLBasisHash, ApplicantID: a.ApplicantID, ImporterID: a.ImporterID, BankID: a.BankID, Amount: cv.OrderData.Amount, Currency: cv.OrderData.Currency, Documents: a.Documents, Invoice: a.Invoice, OnBoardDate: b.Effective.OnBoardDate, LatestShipmentAt: b.CurrentLCVersion.LatestShipmentAt, ExpiryAt: b.CurrentLCVersion.ExpiryAt, PresentationDays: b.CurrentLCVersion.PresentationDays, DeadlineAt: deadline, Remarks: a.Remarks, SubmittedAt: tx.Timestamp, SubmitRevision: a.Revision + 1, RequestID: base.RequestID, TxID: tx.TxID}
			s.DataHash, e = presentationSnapshotHash(*s)
			if e != nil {
				return nil, e
			}
			a.SubmittedAt = tx.Timestamp
			a.SnapshotHash = s.DataHash
		}
	} else if m == "ApproveLCPresentation" {
		if e = ensurePresentationNotSettled(o, a.LCID); e != nil {
			return nil, e
		}
		b, e := loadOrderBLContext(o)
		if e != nil {
			return nil, e
		}
		if basis.ExpectedOrderRevision != o.Revision || basis.ExpectedLCRevision != b.LC.Revision || basis.ExpectedBLRevision != b.BL.Revision {
			return nil, presentationErr(ErrRevisionConflict)
		}
		snapshot, e := readPresentationSnapshot(a)
		if e != nil {
			return nil, e
		}
		if e = requireSettlementEligibility(o, a, snapshot, b, tx.Timestamp); e != nil {
			return nil, e
		}
		if e = precheckSettlementSlots(o, a, settlementID); e != nil {
			return nil, e
		}
		receipt, e = buildSettlementReceipt(snapshot, settlementID, reason, caller, ctx, tx)
		if e != nil {
			return nil, e
		}
		a.SettlementID = receipt.SettlementID
	} else {
		if e = ensurePresentationNotSettled(o, a.LCID); e != nil {
			return nil, e
		}
	}
	if m == "RejectLCPresentation" || m == "ApproveLCPresentation" {
		a.ReviewerID = caller.IdentityID
		a.ReviewedAt = tx.Timestamp
		a.ReviewReason = reason
	}
	if m == "WithdrawLCPresentation" {
		a.WithdrawnAt = tx.Timestamp
		a.WithdrawReason = reason
	}
	a.Status = next
	a.Revision++
	a.UpdatedAt = tx.Timestamp
	if d != nil || s != nil {
		if e = validateStoredPresentationBasis(o, a, s); e != nil {
			return nil, e
		}
	}
	hash, e := hashJSON(a)
	if e != nil {
		return nil, e
	}
	h := &LCPresentationHistory{PresentationID: a.PresentationID, OrderID: a.OrderID, ContractVersion: a.ContractVersion, Revision: a.Revision, Action: m, OldStatus: old.Status, NewStatus: a.Status, OldDataHash: oldHash, NewDataHash: hash, OldLCVersion: old.LCVersion, NewLCVersion: a.LCVersion, OldLCBasisHash: old.LCBasisHash, NewLCBasisHash: a.LCBasisHash, OldBLVersion: old.BLVersion, NewBLVersion: a.BLVersion, OldBLBasisHash: old.BLBasisHash, NewBLBasisHash: a.BLBasisHash, SnapshotHash: a.SnapshotHash, OperatorID: caller.IdentityID, OperatorRole: caller.Role, Reason: reason, RequestID: base.RequestID, TxID: tx.TxID, Timestamp: tx.Timestamp}
	if receipt != nil {
		h.SettlementID = receipt.SettlementID
		h.SettlementHash = receipt.DataHash
	}
	r := presentationResult(a, h)
	data, e = json.Marshal(&r)
	if e != nil {
		return nil, e
	}
	field := versionField(o.OrderID, o.Version)
	if e = blAbsent(KeyLCPresentationHistory, versionField(a.PresentationID, a.Revision), ErrStateCorrupted); e != nil {
		return nil, e
	}
	if create {
		for _, k := range [][2]string{{KeyOrderPresentationIndex, o.OrderID + ":" + a.PresentationID}, {KeyLCPresentationSnapshot, a.PresentationID}, {KeySettlementUniquePresentation, a.PresentationID}, {KeyContractPendingPresentation, field}} {
			if e = blAbsent(k[0], k[1], ErrStateCorrupted); e != nil {
				return nil, e
			}
		}
		if e = createJSONState(KeyLCPresentation, a.PresentationID, a); e != nil {
			return nil, e
		}
		if e = createJSONState(KeyOrderPresentationIndex, o.OrderID+":"+a.PresentationID, a.PresentationID); e != nil {
			return nil, e
		}
		if e = createJSONState(KeyContractPendingPresentation, field, a.PresentationID); e != nil {
			return nil, e
		}
	} else {
		if e = writeJSONState(KeyLCPresentation, a.PresentationID, a); e != nil {
			return nil, e
		}
	}
	if s != nil {
		if e = createJSONState(KeyLCPresentationSnapshot, a.PresentationID, s); e != nil {
			return nil, e
		}
	}
	if !presentationOpen(next) {
		if e = deleteState(KeyContractPendingPresentation, field); e != nil {
			return nil, e
		}
	}
	if e = createJSONState(KeyLCPresentationHistory, versionField(a.PresentationID, a.Revision), h); e != nil {
		return nil, e
	}
	if receipt != nil {
		if e = writeSettlementReceipt(receipt, h); e != nil {
			return nil, e
		}
	}
	if e = createRequestRecord(&OrderRequestRecord{RequestID: ctx.RequestID, CallerID: ctx.CallerID, Method: ctx.Method, OrderID: ctx.OrderID, PayloadHash: ctx.PayloadHash, Result: string(data), TxID: tx.TxID, CreatedAt: tx.Timestamp}); e != nil {
		return nil, e
	}
	return data, nil
}
