package main

import (
	"encoding/json"
	"reflect"
)

func presentationMethod(m string) bool {
	switch m {
	case "CreateLCPresentation", "UpdateLCPresentationDraft", "SubmitLCPresentation", "WithdrawLCPresentation", "RejectLCPresentation", "ApproveLCPresentation":
		return true
	}
	return false
}
func presentationTransition(m, old string) (string, bool) {
	switch m {
	case "CreateLCPresentation":
		if old == "" {
			return PresentationStatusDraft, true
		}
	case "UpdateLCPresentationDraft":
		if old == PresentationStatusDraft {
			return old, true
		}
	case "SubmitLCPresentation":
		if old == PresentationStatusDraft {
			return PresentationStatusPending, true
		}
	case "WithdrawLCPresentation":
		if old == PresentationStatusDraft || old == PresentationStatusPending {
			return PresentationStatusWithdrawn, true
		}
	case "ApproveLCPresentation":
		if old == PresentationStatusPending {
			return PresentationStatusApproved, true
		}
	case "RejectLCPresentation":
		if old == PresentationStatusPending {
			return PresentationStatusRejected, true
		}
	}
	return "", false
}
func presentationOpen(s string) bool {
	return s == PresentationStatusDraft || s == PresentationStatusPending
}
func readPresentationSnapshot(a *LCPresentation) (*LCPresentationSnapshot, error) {
	var s LCPresentationSnapshot
	ok, e := readJSONState(KeyLCPresentationSnapshot, a.PresentationID, &s)
	if e != nil {
		return nil, e
	}
	if a.SubmittedAt == 0 {
		if ok || a.SnapshotHash != "" {
			return nil, tradeCorrupted()
		}
		return nil, nil
	}
	if !ok {
		return nil, tradeCorrupted()
	}
	hash, e := presentationSnapshotHash(s)
	if e != nil {
		return nil, e
	}
	if hash != s.DataHash || hash != a.SnapshotHash || s.PresentationID != a.PresentationID || s.OrderID != a.OrderID || s.ContractVersion != a.ContractVersion || s.LCID != a.LCID || s.LCVersion != a.LCVersion || s.LCDataHash != a.LCBasisHash || s.BLID != a.BLID || s.BLVersion != a.BLVersion || s.BLDataHash != a.BLBasisHash || s.ApplicantID != a.ApplicantID || s.ImporterID != a.ImporterID || s.BankID != a.BankID || s.SubmittedAt != a.SubmittedAt || s.SubmitRevision < 2 || s.SubmitRevision > a.Revision || s.Remarks != a.Remarks || !reflect.DeepEqual(s.Documents, a.Documents) || !reflect.DeepEqual(s.Invoice, a.Invoice) || validateID(s.RequestID) != nil || s.TxID == "" || !pdfHashPattern.MatchString(s.ContractDataHash) {
		return nil, tradeCorrupted()
	}
	return &s, nil
}
func presentationResult(a *LCPresentation, h *LCPresentationHistory) PresentationOperationResult {
	r := PresentationOperationResult{OrderID: a.OrderID, ContractVersion: a.ContractVersion, PresentationID: a.PresentationID, Status: a.Status, Revision: a.Revision, DataHash: h.NewDataHash, LCID: a.LCID, LCVersion: a.LCVersion, BLID: a.BLID, BLVersion: a.BLVersion, SnapshotHash: a.SnapshotHash, RequestID: h.RequestID, TxID: h.TxID}
	if h.Action == "ApproveLCPresentation" {
		r.SettlementID = h.SettlementID
		r.SettlementHash = h.SettlementHash
		r.SettlementStatus = SettlementStatusSettled
	}
	return r
}
func auditPresentationHistory(a *LCPresentation, s *LCPresentationSnapshot, settled *SettlementReceipt) error {
	if tradeNext(a.Revision) != nil {
		return tradeCorrupted()
	}
	var prev LCPresentationHistory
	var submitted bool
	b, e := loadBL(a.BLID)
	if e != nil {
		return blLinkedError(e)
	}
	l, e := loadLC(a.LCID)
	if e != nil {
		return blLinkedError(e)
	}
	for n := int64(1); n <= a.Revision; n++ {
		var h LCPresentationHistory
		ok, e := readJSONState(KeyLCPresentationHistory, versionField(a.PresentationID, n), &h)
		if e != nil {
			return e
		}
		if !ok {
			return tradeCorrupted()
		}
		next, valid := presentationTransition(h.Action, prev.NewStatus)
		if !valid || h.PresentationID != a.PresentationID || h.OrderID != a.OrderID || h.ContractVersion != a.ContractVersion || h.Revision != n || h.OldStatus != prev.NewStatus || h.NewStatus != next || h.OldDataHash != prev.NewDataHash || h.OldLCVersion != prev.NewLCVersion || h.OldLCBasisHash != prev.NewLCBasisHash || h.OldBLVersion != prev.NewBLVersion || h.OldBLBasisHash != prev.NewBLBasisHash || h.NewBLVersion < 1 || !pdfHashPattern.MatchString(h.NewBLBasisHash) || h.NewLCVersion < 1 || !pdfHashPattern.MatchString(h.NewLCBasisHash) || !pdfHashPattern.MatchString(h.NewDataHash) || h.Timestamp <= 0 || h.Timestamp < prev.Timestamp || h.Timestamp < a.CreatedAt || h.Timestamp > a.UpdatedAt || h.TxID == "" || validateID(h.RequestID) != nil || validateReason(h.Reason, h.Action == "RejectLCPresentation") != nil {
			return tradeCorrupted()
		}
		if (h.Action == "CreateLCPresentation" || h.Action == "UpdateLCPresentationDraft" || h.Action == "SubmitLCPresentation") && h.Reason != "" {
			return tradeCorrupted()
		}
		if n == 1 && (h.Action != "CreateLCPresentation" || h.Timestamp != a.CreatedAt) {
			return tradeCorrupted()
		}
		if n > 1 && h.Action != "UpdateLCPresentationDraft" && (h.NewLCVersion != h.OldLCVersion || h.NewLCBasisHash != h.OldLCBasisHash || h.NewBLVersion != h.OldBLVersion || h.NewBLBasisHash != h.OldBLBasisHash) {
			return tradeCorrupted()
		}
		if n == 1 || h.NewLCVersion != prev.NewLCVersion || h.NewLCBasisHash != prev.NewLCBasisHash {
			if h.NewLCVersion > l.Version {
				return tradeCorrupted()
			}
			v, e := loadLCVersion(a.LCID, h.NewLCVersion)
			if e != nil {
				return blLinkedError(e)
			}
			if v.OrderID != a.OrderID || v.ContractVersion != a.ContractVersion || v.DataHash != h.NewLCBasisHash || v.CreatedAt > h.Timestamp || v.ApplicantID != a.ImporterID || v.BeneficiaryID != a.ApplicantID || v.BankID != a.BankID {
				return tradeCorrupted()
			}
		}
		if n == 1 || h.NewBLVersion != prev.NewBLVersion || h.NewBLBasisHash != prev.NewBLBasisHash {
			v, e := loadBLVersion(b, h.NewBLVersion)
			if e != nil {
				return e
			}
			if v.DataHash != h.NewBLBasisHash || v.CreatedAt > h.Timestamp {
				return tradeCorrupted()
			}
		}
		who, role := a.ApplicantID, RoleExporter
		if h.Action == "RejectLCPresentation" || h.Action == "ApproveLCPresentation" {
			who, role = a.BankID, RoleBank
		}
		if h.Action == "ApproveLCPresentation" {
			if settled == nil || n != a.Revision || !submitted || h.SettlementID != settled.SettlementID || h.SettlementHash != settled.DataHash || h.RequestID != settled.RequestID || h.TxID != settled.TxID || h.Timestamp != settled.SettledAt || h.Reason != settled.ReviewReason {
				return tradeCorrupted()
			}
		} else if h.SettlementID != "" || h.SettlementHash != "" {
			return tradeCorrupted()
		}
		if h.OperatorID != who || h.OperatorRole != role {
			return tradeCorrupted()
		}
		if h.Action == "SubmitLCPresentation" {
			if submitted || s == nil || h.Timestamp != s.SubmittedAt || h.Revision != s.SubmitRevision || h.RequestID != s.RequestID || h.TxID != s.TxID || h.NewLCVersion != s.LCVersion || h.NewLCBasisHash != s.LCDataHash || h.NewBLVersion != s.BLVersion || h.NewBLBasisHash != s.BLDataHash {
				return tradeCorrupted()
			}
			submitted = true
		}
		if submitted {
			if h.SnapshotHash != a.SnapshotHash {
				return tradeCorrupted()
			}
		} else if h.SnapshotHash != "" {
			return tradeCorrupted()
		}
		rec, ok, e := loadRequestRecord(who, h.RequestID)
		if e != nil {
			return e
		}
		if !ok || rec.Method != h.Action || rec.OrderID != a.OrderID || rec.TxID != h.TxID || rec.CreatedAt != h.Timestamp || !pdfHashPattern.MatchString(rec.PayloadHash) {
			return tradeCorrupted()
		}
		var r PresentationOperationResult
		if json.Unmarshal([]byte(rec.Result), &r) != nil || r.OrderID != a.OrderID || r.PresentationID != a.PresentationID || r.ContractVersion != a.ContractVersion || r.Status != h.NewStatus || r.Revision != n || r.DataHash != h.NewDataHash || r.LCID != a.LCID || r.LCVersion != h.NewLCVersion || r.BLID != a.BLID || r.BLVersion != h.NewBLVersion || r.SnapshotHash != h.SnapshotHash || r.RequestID != h.RequestID || r.TxID != h.TxID {
			return tradeCorrupted()
		}
		if h.Action == "ApproveLCPresentation" {
			if r.SettlementID != h.SettlementID || r.SettlementHash != h.SettlementHash || r.SettlementStatus != SettlementStatusSettled {
				return tradeCorrupted()
			}
		} else if r.SettlementID != "" || r.SettlementHash != "" || r.SettlementStatus != "" {
			return tradeCorrupted()
		}
		if n == a.Revision && r.BLVersion != a.BLVersion {
			return tradeCorrupted()
		}
		if h.Action == "RejectLCPresentation" && (a.ReviewerID != who || a.ReviewedAt != h.Timestamp || a.ReviewReason != h.Reason) {
			return tradeCorrupted()
		}
		if h.Action == "WithdrawLCPresentation" && (a.WithdrawnAt != h.Timestamp || a.WithdrawReason != h.Reason) {
			return tradeCorrupted()
		}
		prev = h
	}
	hash, e := hashJSON(a)
	if e != nil {
		return e
	}
	if prev.NewStatus != a.Status || prev.NewDataHash != hash || prev.NewLCVersion != a.LCVersion || prev.NewLCBasisHash != a.LCBasisHash || prev.NewBLVersion != a.BLVersion || prev.NewBLBasisHash != a.BLBasisHash || prev.Timestamp != a.UpdatedAt || submitted != (s != nil) {
		return tradeCorrupted()
	}
	return auditTradeNextSlots(a.PresentationID, a.Revision, KeyLCPresentationHistory)
}

// 加载并校验信用证交单记录
func loadLCPresentation(o *TradeOrder, id string) (*LCPresentation, error) {
	if validateID(id) != nil {
		return nil, presentationErr(ErrInvalidArgument)
	}
	var a LCPresentation
	ok, e := readJSONState(KeyLCPresentation, id, &a)
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, presentationErr(ErrPresentationNotFound)
	}
	if a.OrderID != o.OrderID {
		return nil, presentationErr(ErrPermissionDenied)
	}
	if a.PresentationID != id || a.ContractVersion != o.Version || a.ApplicantID != o.ExporterID || a.ImporterID != o.ImporterID || a.BankID != o.BankID || validateID(a.LCID) != nil || validateID(a.BLID) != nil || a.LCVersion < 1 || a.BLVersion < 1 || !pdfHashPattern.MatchString(a.LCBasisHash) || !pdfHashPattern.MatchString(a.BLBasisHash) || a.Revision < 1 || a.CreatedAt <= 0 || a.UpdatedAt < a.CreatedAt {
		return nil, tradeCorrupted()
	}
	switch a.Status {
	case PresentationStatusDraft:
		if a.SubmittedAt != 0 {
			return nil, tradeCorrupted()
		}
	case PresentationStatusPending, PresentationStatusRejected, PresentationStatusApproved:
		if a.SubmittedAt <= 0 {
			return nil, tradeCorrupted()
		}
	case PresentationStatusWithdrawn:
	default:
		return nil, tradeCorrupted()
	}
	if a.SubmittedAt != 0 && (a.SubmittedAt < a.CreatedAt || a.SubmittedAt > a.UpdatedAt) {
		return nil, tradeCorrupted()
	}
	if a.Status != PresentationStatusRejected && a.Status != PresentationStatusApproved && (a.ReviewerID != "" || a.ReviewedAt != 0 || a.ReviewReason != "") {
		return nil, tradeCorrupted()
	}
	if a.Status != PresentationStatusWithdrawn && (a.WithdrawnAt != 0 || a.WithdrawReason != "") {
		return nil, tradeCorrupted()
	}
	if e = validatePresentationDraftData(o, &a); e != nil {
		return nil, e
	}
	if e = requireTradeIndexValue(KeyOrderPresentationIndex, o.OrderID+":"+id, id); e != nil {
		return nil, e
	}
	pid, exists, e := lcIndex(KeyContractPendingPresentation, versionField(o.OrderID, a.ContractVersion))
	if e != nil {
		return nil, e
	}
	if (exists && pid == id) != presentationOpen(a.Status) {
		return nil, tradeCorrupted()
	}
	s, e := readPresentationSnapshot(&a)
	if e != nil {
		return nil, e
	}
	if e = validateStoredPresentationBasis(o, &a, s); e != nil {
		return nil, e
	}
	var settled *SettlementReceipt
	if a.Status == PresentationStatusApproved {
		settled, e = readSettlementForPresentation(o, &a, s)
		if e != nil {
			return nil, e
		}
	} else {
		if a.SettlementID != "" {
			return nil, tradeCorrupted()
		}
		if e = blAbsent(KeySettlementUniquePresentation, id, ErrStateCorrupted); e != nil {
			return nil, e
		}
	}
	if e = auditPresentationHistory(&a, s, settled); e != nil {
		return nil, e
	}
	return &a, nil
}
func loadPendingPresentation(o *TradeOrder) (*LCPresentation, error) {
	field := versionField(o.OrderID, o.Version)
	id, ok, e := lcIndex(KeyContractPendingPresentation, field)
	if e != nil {
		return nil, e
	}
	if !ok {
		ids, scanErr := readTradeIndexRange(KeyOrderPresentationIndex, o.OrderID+":", o.OrderID+";")
		if scanErr != nil {
			return nil, scanErr
		}
		for _, presentationID := range ids {
			var candidate LCPresentation
			exists, readErr := readJSONState(KeyLCPresentation, presentationID, &candidate)
			if readErr != nil {
				return nil, readErr
			}
			if !exists || candidate.PresentationID != presentationID || candidate.OrderID != o.OrderID {
				return nil, tradeCorrupted()
			}
			if candidate.ContractVersion == o.Version && presentationOpen(candidate.Status) {
				return nil, tradeCorrupted()
			}
		}
		return nil, nil
	}
	a, e := loadLCPresentation(o, id)
	if e != nil {
		if e.Error() == ErrPresentationNotFound || e.Error() == ErrPermissionDenied {
			return nil, tradeCorrupted()
		}
		return nil, e
	}
	if !presentationOpen(a.Status) {
		return nil, tradeCorrupted()
	}
	return a, nil
}

func ensurePresentationNotSettled(o *TradeOrder, lcID string) error {
	r, e := loadOrderSettlementContext(o, lcID)
	if e != nil {
		return e
	}
	if r != nil {
		return presentationErr(ErrSettlementAlreadyExists)
	}
	return nil
}
func ensureLCContentUnlocked(o *TradeOrder, l *LetterOfCredit) error {
	r, e := loadOrderSettlementContext(o, l.LCID)
	if e != nil {
		return e
	}
	if r != nil {
		return presentationErr(ErrLCContentLocked)
	}
	a, e := loadPendingPresentation(o)
	if e != nil {
		return e
	}
	if a != nil {
		if a.LCID != l.LCID {
			return tradeCorrupted()
		}
		if a.Status == PresentationStatusPending {
			return presentationErr(ErrLCContentLocked)
		}
	}
	return nil
}
