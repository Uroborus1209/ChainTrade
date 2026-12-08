package main

import (
	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
	"encoding/json"
	"errors"
	"math"
	"reflect"
)

func isLCWriteMethod(m string) bool {
	if lcAmendmentMethod(m) {
		return true
	}
	switch m {
	case "CreateLCApplication", "UpdateLCApplicationDraft", "SubmitLCApplication", "WithdrawLCApplication", "ApproveLCApplication", "RejectLCApplication":
		return true
	}
	return false
}
func validLCReplay(m string, r *LCOperationResult) bool {
	if lcAmendmentMethod(m) {
		return validLCAmendmentReplay(m, r)
	}
	if validateID(r.ApplicationID) != nil || r.ContractVersion < 1 || r.ApplicationRevision < 1 || r.AmendmentID != "" || r.AmendmentStatus != "" || r.AmendmentRevision != 0 {
		return false
	}
	if m == "ApproveLCApplication" {
		return r.ApplicationStatus == LCApplicationStatusApproved && validateID(r.LCID) == nil && r.LCStatus == LCStatusIssued && r.LCVersion == 1 && r.LCRevision == 1 && r.BeneficiaryStatus == LCBeneficiaryStatusPending
	}
	if r.LCID != "" || r.LCStatus != "" || r.LCVersion != 0 || r.LCRevision != 0 || r.BeneficiaryStatus != "" {
		return false
	}
	switch m {
	case "CreateLCApplication":
		return r.ApplicationStatus == LCApplicationStatusDraft && r.ApplicationRevision == 1
	case "UpdateLCApplicationDraft":
		return r.ApplicationStatus == LCApplicationStatusDraft && r.ApplicationRevision > 1
	case "SubmitLCApplication":
		return r.ApplicationStatus == LCApplicationStatusPending && r.ApplicationRevision > 1
	case "WithdrawLCApplication":
		return r.ApplicationStatus == LCApplicationStatusWithdrawn && r.ApplicationRevision > 1
	case "RejectLCApplication":
		return r.ApplicationStatus == LCApplicationStatusRejected && r.ApplicationRevision > 1
	}
	return false
}
func (c *CrossBorderTradeContract) lcApplication(m string) protogo.Response {
	b, e := executeLCApplication(m)
	if e != nil {
		return sdk.Error(e.Error())
	}
	return sdk.Success(b)
}
func executeLCApplication(m string) ([]byte, error) {
	var base LCRequestBase
	var terms LCTermsInput
	var rev, cv, orev int64
	var reason, lcid string
	var file DocumentFile
	var payload interface{}
	switch m {
	case "CreateLCApplication":
		var r CreateLCApplicationRequest
		if e := decodeRequest(&r); e != nil {
			return nil, e
		}
		base = r.LCRequestBase
		terms = r.LCTermsInput
		cv = r.ContractVersion
		payload = r
	case "UpdateLCApplicationDraft":
		var r UpdateLCApplicationRequest
		if e := decodeRequest(&r); e != nil {
			return nil, e
		}
		base = r.LCRequestBase
		terms = r.LCTermsInput
		rev = r.ExpectedRevision
		payload = r
	case "SubmitLCApplication":
		var r LCApplicationWriteRequest
		if e := decodeRequest(&r); e != nil {
			return nil, e
		}
		base = r.LCRequestBase
		rev = r.ExpectedRevision
		payload = r
	case "ApproveLCApplication":
		var r ApproveLCApplicationRequest
		if e := decodeRequest(&r); e != nil {
			return nil, e
		}
		base = r.LCRequestBase
		rev = r.ExpectedApplicationRevision
		orev = r.ExpectedOrderRevision
		reason = r.Reason
		lcid = r.LCID
		file = r.DocumentFile
		payload = r
	case "WithdrawLCApplication", "RejectLCApplication":
		var r ReviewLCApplicationRequest
		if e := decodeRequest(&r); e != nil {
			return nil, e
		}
		base = r.LCRequestBase
		rev = r.ExpectedRevision
		reason = r.Reason
		payload = r
	default:
		return nil, errors.New(ErrInvalidMethod)
	}
	if e := validateID(base.OrderID); e != nil {
		return nil, e
	}
	if e := validateID(base.ApplicationID); e != nil {
		return nil, e
	}
	caller, e := getCallerIdentity()
	if e != nil {
		return nil, e
	}
	o, e := loadOrder(base.OrderID)
	if e != nil {
		return nil, e
	}
	if m == "ApproveLCApplication" || m == "RejectLCApplication" {
		e = requireOrderBank(caller, o)
	} else {
		e = requireOrderImporter(caller, o)
	}
	if e != nil {
		return nil, e
	}
	ctx, e := newIdempotencyContext(caller, base.RequestID, m, base.OrderID, payload)
	if e != nil {
		return nil, e
	}
	if b, replay, e := checkIdempotency(ctx); e != nil || replay {
		return b, e
	}
	if e = requireOrderStatus(o, OrderStatusConfirmed); e != nil {
		return nil, e
	}
	if e = validateCurrentOrderVersion(o); e != nil {
		return nil, e
	}
	if o.LCOpened {
		return nil, errors.New(ErrLCAlreadyExists)
	}
	if _, ok, e := lcIndex(KeyOrderLCUnique, o.OrderID); e != nil {
		return nil, e
	} else if ok {
		return nil, errors.New(ErrStateCorrupted)
	}
	tx, e := getTransactionInfo()
	if e != nil {
		return nil, e
	}
	creating := m == "CreateLCApplication"
	var a *LCApplication
	var old *LCApplication
	if creating {
		if cv != o.Version || cv < 1 {
			return nil, errors.New(ErrVersionConflict)
		}
		if ok, e := stateExists(KeyLCApplication, base.ApplicationID); e != nil {
			return nil, e
		} else if ok {
			return nil, errors.New(ErrLCApplicationAlreadyExists)
		}
		a = &LCApplication{ApplicationID: base.ApplicationID, OrderID: o.OrderID, ContractVersion: cv, ApplicantID: o.ImporterID, BeneficiaryID: o.ExporterID, BankID: o.BankID, Status: LCApplicationStatusDraft, Revision: 1, CreatedAt: tx.Timestamp, UpdatedAt: tx.Timestamp}
		if e = normalizeLCTerms(&terms, tx.Timestamp); e != nil {
			return nil, e
		}
		a.LCBusinessData = LCBusinessData{o.Amount, o.Currency, terms}
	} else {
		a, e = loadLCApplication(base.ApplicationID)
		if e != nil {
			return nil, e
		}
		if a.OrderID != o.OrderID {
			return nil, errors.New(ErrPermissionDenied)
		}
		if a.ContractVersion != o.Version {
			return nil, errors.New(ErrVersionConflict)
		}
		if a.ApplicantID != o.ImporterID || a.BeneficiaryID != o.ExporterID || a.BankID != o.BankID || a.Amount != o.Amount || a.Currency != o.Currency || a.IssuedLCID != "" && (a.Status != LCApplicationStatusApproved) {
			return nil, errors.New(ErrStateCorrupted)
		}
		if rev < 1 {
			return nil, errors.New(ErrInvalidArgument)
		}
		if a.Revision != rev {
			return nil, errors.New(ErrRevisionConflict)
		}
		if a.Revision == math.MaxInt64 || tx.Timestamp < a.UpdatedAt {
			return nil, errors.New(ErrStateCorrupted)
		}
		copyA := *a
		old = &copyA
		a.Revision++
		a.UpdatedAt = tx.Timestamp
	}
	field := versionField(o.OrderID, o.Version)
	pending, ok, e := lcIndex(KeyContractPendingLCApplication, field)
	if e != nil {
		return nil, e
	}
	if creating {
		if !ok {
			ids, scanErr := readTradeIndexRange(KeyOrderLCApplicationIndex, o.OrderID+":", o.OrderID+";")
			if scanErr != nil {
				return nil, scanErr
			}
			for _, existingID := range ids {
				candidate, loadErr := loadLCApplication(existingID)
				if loadErr != nil {
					return nil, loadErr
				}
				if candidate.OrderID != o.OrderID {
					return nil, errors.New(ErrStateCorrupted)
				}
				if candidate.ContractVersion == o.Version && (candidate.Status == LCApplicationStatusDraft || candidate.Status == LCApplicationStatusPending) {
					return nil, errors.New(ErrStateCorrupted)
				}
			}
		}
		if ok {
			candidate, err := loadLCApplication(pending)
			if err != nil {
				if err.Error() == ErrLCApplicationNotFound {
					return nil, errors.New(ErrStateCorrupted)
				}
				return nil, err
			}
			if candidate.OrderID != o.OrderID || candidate.ContractVersion != o.Version || (candidate.Status != LCApplicationStatusDraft && candidate.Status != LCApplicationStatusPending) {
				return nil, errors.New(ErrStateCorrupted)
			}
			return nil, errors.New(ErrPendingLCApplication)
		}
	} else {
		idx, exists, err := lcIndex(KeyOrderLCApplicationIndex, o.OrderID+":"+a.ApplicationID)
		if err != nil {
			return nil, err
		}
		if !exists || idx != a.ApplicationID {
			return nil, errors.New(ErrStateCorrupted)
		}
		if a.Status != LCApplicationStatusDraft && a.Status != LCApplicationStatusPending {
			return nil, errors.New(ErrInvalidLCApplicationStatus)
		}
		if !ok || pending != a.ApplicationID {
			return nil, errors.New(ErrStateCorrupted)
		}
	}
	var lc *LetterOfCredit
	var v *LCVersion
	switch m {
	case "UpdateLCApplicationDraft":
		if a.Status != LCApplicationStatusDraft {
			return nil, errors.New(ErrInvalidLCApplicationStatus)
		}
		if e = normalizeLCTerms(&terms, tx.Timestamp); e != nil {
			return nil, e
		}
		if reflect.DeepEqual(terms, a.LCTermsInput) {
			return nil, errors.New(ErrLCDataUnchanged)
		}
		a.LCTermsInput = terms
	case "SubmitLCApplication":
		if a.Status != LCApplicationStatusDraft {
			return nil, errors.New(ErrInvalidLCApplicationStatus)
		}
		if e = normalizeLCTerms(&a.LCTermsInput, tx.Timestamp); e != nil {
			return nil, e
		}
		a.Status = LCApplicationStatusPending
		a.SubmittedAt = tx.Timestamp
	case "WithdrawLCApplication":
		if e = validateReason(reason, true); e != nil {
			return nil, e
		}
		a.Status = LCApplicationStatusWithdrawn
		a.WithdrawReason = reason
		a.WithdrawnAt = tx.Timestamp
	case "RejectLCApplication", "ApproveLCApplication":
		if a.Status != LCApplicationStatusPending {
			return nil, errors.New(ErrInvalidLCApplicationStatus)
		}
		if e = validateReason(reason, m == "RejectLCApplication"); e != nil {
			return nil, e
		}
		a.ReviewerID = caller.IdentityID
		a.ReviewReason = reason
		a.ReviewedAt = tx.Timestamp
		a.Status = LCApplicationStatusRejected
		if m == "ApproveLCApplication" {
			if e = validateID(lcid); e != nil {
				return nil, e
			}
			if e = checkRevision(o, orev); e != nil {
				return nil, e
			}
			if o.Revision == math.MaxInt64 || tx.Timestamp < o.UpdatedAt {
				return nil, errors.New(ErrStateCorrupted)
			}
			if e = ensureNoPendingApplication(o.OrderID); e != nil {
				return nil, e
			}
			if e = ensureOrderUnlocked(o); e != nil {
				return nil, e
			}
			if e = normalizeLCTerms(&a.LCTermsInput, tx.Timestamp); e != nil {
				return nil, e
			}
			if e = normalizeLCFile(&file); e != nil {
				return nil, e
			}
			if exists, e := stateExists(KeyLC, lcid); e != nil {
				return nil, e
			} else if exists {
				return nil, errors.New(ErrLCAlreadyExists)
			}
			docID, exists, e := lcIndex(KeyContractDocumentUnique, field)
			if e != nil {
				return nil, e
			}
			if !exists {
				return nil, errors.New(ErrLCContractDocumentRequired)
			}
			d, e := documentDetail(o, docID)
			if e != nil {
				return nil, e
			}
			if d.Document.ContractVersion != o.Version || !d.IsCurrentContract || d.Effective == nil || d.Effective.Status != DocumentStatusApproved {
				return nil, errors.New(ErrLCContractDocumentRequired)
			}
			a.Status = LCApplicationStatusApproved
			a.IssuedLCID = lcid
			lc = &LetterOfCredit{LCID: lcid, ApplicationID: a.ApplicationID, OrderID: o.OrderID, ContractVersion: o.Version, ApplicantID: o.ImporterID, BeneficiaryID: o.ExporterID, BankID: o.BankID, Status: LCStatusIssued, Version: 1, Revision: 1, BeneficiaryStatus: LCBeneficiaryStatusPending, IssuedAt: tx.Timestamp, UpdatedAt: tx.Timestamp}
			v = &LCVersion{LCID: lcid, Version: 1, OrderID: o.OrderID, ContractVersion: o.Version, ApplicantID: o.ImporterID, BeneficiaryID: o.ExporterID, BankID: o.BankID, LCBusinessData: a.LCBusinessData, DocumentFile: file, ContractDocumentID: docID, ContractDocumentVersion: d.Effective.Version, ContractDocumentHash: d.Effective.FileHash, OperatorID: caller.IdentityID, Operation: OperationOpenLC, CreatedAt: tx.Timestamp, TxID: tx.TxID}
			v.DataHash, e = hashJSON(v)
			if e != nil {
				return nil, e
			}
		}
	}
	h := LCApplicationHistory{ApplicationID: a.ApplicationID, OrderID: o.OrderID, Revision: a.Revision, Action: m, OperatorID: caller.IdentityID, OperatorRole: caller.Role, NewStatus: a.Status, NewData: a.LCBusinessData, Reason: reason, RequestID: ctx.RequestID, TxID: tx.TxID, Timestamp: tx.Timestamp}
	if old != nil {
		h.OldStatus = old.Status
		h.OldData = &old.LCBusinessData
	}
	if creating {
		if e = createJSONState(KeyLCApplication, a.ApplicationID, a); e != nil {
			return nil, e
		}
		if e = createJSONState(KeyOrderLCApplicationIndex, o.OrderID+":"+a.ApplicationID, a.ApplicationID); e != nil {
			return nil, e
		}
		if e = createJSONState(KeyContractPendingLCApplication, field, a.ApplicationID); e != nil {
			return nil, e
		}
	} else {
		if e = writeJSONState(KeyLCApplication, a.ApplicationID, a); e != nil {
			return nil, e
		}
		if a.Status == LCApplicationStatusApproved || a.Status == LCApplicationStatusRejected || a.Status == LCApplicationStatusWithdrawn {
			if e = deleteState(KeyContractPendingLCApplication, field); e != nil {
				return nil, e
			}
		}
	}
	if e = createJSONState(KeyLCApplicationHistory, versionField(a.ApplicationID, a.Revision), &h); e != nil {
		return nil, e
	}
	r := LCOperationResult{OrderID: o.OrderID, ContractVersion: o.Version, ApplicationID: a.ApplicationID, ApplicationStatus: a.Status, ApplicationRevision: a.Revision, RequestID: ctx.RequestID, TxID: tx.TxID}
	if lc != nil {
		for _, w := range []struct {
			k, f string
			v    interface{}
		}{{KeyLC, lcid, lc}, {KeyLCVersion, versionField(lcid, 1), v}, {KeyOrderLCUnique, o.OrderID, lcid}, {KeyLCHistory, versionField(lcid, 1), &LCHistory{LCID: lcid, OrderID: o.OrderID, ApplicationID: a.ApplicationID, Revision: 1, NewVersion: 1, Action: OperationOpenLC, OperatorID: caller.IdentityID, OperatorRole: caller.Role, NewStatus: LCStatusIssued, NewDataHash: v.DataHash, Reason: reason, RequestID: ctx.RequestID, TxID: tx.TxID, Timestamp: tx.Timestamp}}} {
			if e = createJSONState(w.k, w.f, w.v); e != nil {
				return nil, e
			}
		}
		o.LCOpened = true
		o.Revision++
		o.UpdatedAt = tx.Timestamp
		if e = saveOrder(o); e != nil {
			return nil, e
		}
		if e = appendOrderHistory(&OrderHistory{OrderID: o.OrderID, Operation: OperationOpenLC, OperatorID: caller.IdentityID, OperatorOrg: caller.OrgID, OldStatus: o.Status, NewStatus: o.Status, OldVersion: o.Version, NewVersion: o.Version, OldRevision: o.Revision - 1, NewRevision: o.Revision, RelatedID: lcid, Reason: reason, RequestID: ctx.RequestID, Timestamp: tx.Timestamp, TxID: tx.TxID}); e != nil {
			return nil, e
		}
		r.LCID = lcid
		r.LCStatus = lc.Status
		r.LCVersion = 1
		r.LCRevision = 1
		r.BeneficiaryStatus = lc.BeneficiaryStatus
	}
	b, e := json.Marshal(&r)
	if e != nil {
		return nil, errors.New(ErrJSONEncode)
	}
	if e = createRequestRecord(&OrderRequestRecord{RequestID: ctx.RequestID, CallerID: ctx.CallerID, Method: m, OrderID: o.OrderID, PayloadHash: ctx.PayloadHash, Result: string(b), TxID: tx.TxID, CreatedAt: tx.Timestamp}); e != nil {
		return nil, e
	}
	return b, nil
}
