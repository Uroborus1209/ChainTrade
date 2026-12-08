package main

import (
	"encoding/json"
	"errors"
	"reflect"
)

// 提单业务只读上下文
type BLContext struct {
	BL               *BillOfLading
	Effective        *BLVersion
	Document         *DocumentDetailResult
	LC               *LetterOfCredit
	BasisLC          *LCVersion
	CurrentLCVersion *LCVersion
}

// 统一处理关联记录缺失及读取错误
func blLinkedError(e error) error {
	if e == nil {
		return nil
	}
	switch e.Error() {
	case ErrBLNotFound, ErrOrderNotFound, ErrDocumentNotFound, ErrVersionNotFound, ErrVersionConflict, ErrLCNotFound, ErrLCApplicationNotFound, ErrLCAmendmentNotFound, ErrBLAmendmentNotFound, ErrBLTransferNotFound, ErrBLSurrenderNotFound, ErrPermissionDenied:
		return errors.New(ErrStateCorrupted)
	}
	return e
}

// 加载并校验订单提单上下文
func loadOrderBLContext(o *TradeOrder) (*BLContext, error) {
	bad := errors.New(ErrStateCorrupted)
	if o == nil || validateID(o.OrderID) != nil {
		return nil, errors.New(ErrInvalidArgument)
	}
	id, exists, e := lcIndex(KeyOrderBLUnique, o.OrderID)
	if e != nil {
		return nil, e
	}
	if exists != o.BLIssued {
		return nil, bad
	}
	if !exists {
		return nil, errors.New(ErrBLNotFound)
	}
	if !o.LCOpened || (o.Status != OrderStatusConfirmed && o.Status != OrderStatusCompleted) {
		return nil, bad
	}
	b, e := loadBL(id)
	if e != nil {
		return nil, blLinkedError(e)
	}
	if !validBLFormalMaster(b, o) || b.IssuedAt < o.ConfirmedAt || b.IssuedAt > o.UpdatedAt {
		return nil, bad
	}
	if e = blAbsent(KeyContractPendingBLDraft, versionField(o.OrderID, o.Version), ErrStateCorrupted); e != nil {
		return nil, e
	}
	if e = ensureNoPendingApplication(o.OrderID); e != nil {
		if e.Error() == ErrPendingAmendment || e.Error() == ErrPendingCancellation {
			return nil, bad
		}
		return nil, e
	}
	l, current, e := loadOrderLCContext(o)
	if e != nil {
		return nil, blLinkedError(e)
	}
	if l.LCID != b.LCID || l.Version < b.LCVersion || l.BeneficiaryStatus != LCBeneficiaryStatusAccepted || l.IssuedAt > b.IssuedAt {
		return nil, bad
	}
	basis := current
	if b.LCVersion != current.Version {
		basis, e = loadLCVersion(b.LCID, b.LCVersion)
		if e != nil {
			return nil, blLinkedError(e)
		}
	}
	if basis.DataHash != b.LCBasisHash || basis.OrderID != o.OrderID || basis.ContractVersion != o.Version || basis.ApplicantID != o.ImporterID || basis.BeneficiaryID != o.ExporterID || basis.BankID != o.BankID || basis.Amount != o.Amount || basis.Currency != o.Currency || basis.CreatedAt < l.IssuedAt || basis.CreatedAt > b.IssuedAt || b.IssuedAt >= basis.ExpiryAt || basis.TxID == "" || basis.ContractDocumentID != current.ContractDocumentID || basis.ContractDocumentVersion != current.ContractDocumentVersion || basis.ContractDocumentHash != current.ContractDocumentHash {
		return nil, bad
	}
	if l.Version == b.LCVersion && l.BeneficiaryAt > b.IssuedAt {
		return nil, bad
	}
	if basis.Version > 1 {
		a, e := loadLCAmendment(basis.AmendmentID)
		if e != nil {
			return nil, blLinkedError(e)
		}
		if basis.Operation != "AcceptLCAmendment" || basis.OperatorID != b.ExporterID || a.Status != LCAmendmentStatusAccepted || a.LCID != l.LCID || a.OrderID != o.OrderID || a.NewVersion != basis.Version || a.ApplicantID != b.ImporterID || a.BankReviewerID != b.BankID || a.BeneficiaryID != b.ExporterID || a.BeneficiaryAt != basis.CreatedAt || !reflect.DeepEqual(a.ProposedData, basis.LCBusinessData) || a.ProposedFile != basis.DocumentFile {
			return nil, bad
		}
		if e = blRequireIndex(KeyLCAmendmentIndex, l.LCID+":"+a.AmendmentID, a.AmendmentID); e != nil {
			return nil, e
		}
	}
	d, e := loadDocument(b.DocumentID)
	if e != nil {
		return nil, blLinkedError(e)
	}
	if e = blRequireIndex(KeyBLDocumentUnique, b.DocumentID, b.BLID); e != nil {
		return nil, e
	}
	detail, e := checkBLDocumentDetail(o, d, b, basis)
	if e != nil {
		return nil, blLinkedError(e)
	}
	v, e := loadBLVersion(b, b.Version)
	if e != nil {
		return nil, e
	}
	var h DocumentHistory
	ok, e := readJSONState(KeyDocumentHistory, versionField(b.DocumentID, 1), &h)
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, bad
	}
	rec, ok, e := loadRequestRecord(b.CarrierID, h.RequestID)
	if e != nil {
		return nil, e
	}
	var r BLOperationResult
	if !ok || rec.Method != "IssueBL" || rec.OrderID != o.OrderID || rec.TxID != h.TxID || rec.CreatedAt != b.IssuedAt || validatePDFHash(rec.PayloadHash) != nil || json.Unmarshal([]byte(rec.Result), &r) != nil || !validBLReplay("IssueBL", &r) || r.OrderID != b.OrderID || r.BLID != b.BLID || r.ContractVersion != b.ContractVersion || r.LCID != b.LCID || r.LCVersion != b.LCVersion || r.DocumentID != b.DocumentID || r.HolderID != b.ExporterID || r.RequestID != h.RequestID || r.TxID != h.TxID || r.Revision > b.Revision || r.OrderRevision > o.Revision {
		return nil, bad
	}
	var issue BLHistory
	ok, e = readJSONState(KeyBLHistory, versionField(b.BLID, r.Revision), &issue)
	if e != nil {
		return nil, e
	}
	first, e := loadBLVersion(b, 1)
	if e != nil {
		return nil, e
	}
	if !ok || issue.BLID != b.BLID || issue.OrderID != b.OrderID || issue.Revision != r.Revision || issue.Action != "IssueBL" || issue.OldStatus != BLStatusDraft || issue.NewStatus != BLStatusIssued || issue.OldVersion != 0 || issue.NewVersion != 1 || issue.OldHolderID != "" || issue.NewHolderID != b.ExporterID || issue.OldConfirmationStatus != "" || issue.NewConfirmationStatus != BLConfirmationPending || issue.NewDataHash != first.DataHash || issue.OperatorID != b.CarrierID || issue.OperatorRole != RoleCarrier || issue.Timestamp != b.IssuedAt || issue.RequestID != h.RequestID || issue.TxID != h.TxID {
		return nil, bad
	}
	draft, e := loadBLDraft(b)
	if e != nil {
		return nil, e
	}
	draftHash, e := blDraftHash(draft)
	if e != nil {
		return nil, e
	}
	if issue.OldDataHash != draftHash || issue.Reason != "" || issue.AmendmentID != "" || issue.TransferID != "" || issue.SurrenderID != "" || issue.OldApplicationStatus != "" || issue.NewApplicationStatus != "" {
		return nil, bad
	}
	seq, e := loadHistorySequence(o.OrderID)
	if e != nil {
		return nil, e
	}
	if seq != o.Revision || r.OrderRevision < 2 || r.OrderRevision > seq {
		return nil, bad
	}
	var oh OrderHistory
	ok, e = readJSONState(KeyOrderHistory, historyField(o.OrderID, r.OrderRevision), &oh)
	if e != nil {
		return nil, e
	}
	if !ok || validateOrderHistoryRecord(o.OrderID, &oh, r.OrderRevision) != nil || oh.Operation != OperationIssueBL || oh.RelatedID != b.BLID || oh.OperatorID != b.CarrierID || oh.OperatorOrg != OrgCarrier || oh.OldStatus != OrderStatusConfirmed || oh.NewStatus != OrderStatusConfirmed || oh.OldVersion != b.ContractVersion || oh.NewVersion != b.ContractVersion || oh.OldRevision != r.OrderRevision-1 || oh.NewRevision != r.OrderRevision || oh.RequestID != h.RequestID || oh.TxID != h.TxID || oh.Timestamp != b.IssuedAt || oh.Reason != "" {
		return nil, bad
	}
	result := &BLContext{BL: b, Effective: v, Document: detail, LC: l, BasisLC: basis, CurrentLCVersion: current}
	if b.Status == BLStatusDelivered {
		ship, e := loadOrderShipmentContext(o, b)
		if e != nil {
			return nil, tradeSpecializedLinkedDelivery(e)
		}
		release, e := readCustomsRelease(o)
		if e != nil {
			if e.Error() == ErrCustomsReleaseRequired {
				return nil, bad
			}
			return nil, e
		}
		if _, e = loadTradeDeliveryContext(o, result, ship, release); e != nil {
			return nil, tradeSpecializedLinkedDelivery(e)
		}
	} else if e = blAbsent(KeyDeliveryUniqueOrder, o.OrderID, ErrStateCorrupted); e != nil {
		return nil, e
	}
	if b.TransferCount >= 1 {
		if e = auditBLHistory(o, b, result); e != nil {
			return nil, blLinkedError(e)
		}
	}

	return result, nil
}

// 查询提单关联单证详情
func blDocumentDetail(o *TradeOrder, d *TradeDocument) (*DocumentDetailResult, error) {
	ctx, e := loadOrderBLContext(o)
	if e != nil {
		return nil, blLinkedError(e)
	}
	if d == nil || !reflect.DeepEqual(d, ctx.Document.Document) {
		return nil, errors.New(ErrStateCorrupted)
	}
	return ctx.Document, nil
}

// 校验交单所需的提单条件
func requireBLForPresentation(o *TradeOrder) (*BLContext, error) {
	ctx, e := loadOrderBLContext(o)
	if e != nil {
		return nil, e
	}
	if o.Status != OrderStatusConfirmed || ctx.BL.Status != BLStatusIssued {
		return nil, errors.New(ErrInvalidBLStatus)
	}
	if ctx.BL.ConfirmationStatus != BLConfirmationAccepted {
		return nil, errors.New(ErrBLNotAccepted)
	}
	if ctx.BL.PendingAmendmentID != "" {
		return nil, errors.New(ErrPendingBLAmendment)
	}
	return ctx, nil
}

// 加载结算所需的提单上下文
func loadBLSettlementContext(o *TradeOrder) (*BLContext, error) {
	return requireBLForPresentation(o)
}

// 校验交付所需的提单条件
func requireBLForDelivery(o *TradeOrder) (*BLContext, error) {
	ctx, e := loadOrderBLContext(o)
	if e != nil {
		return nil, e
	}
	if o.Status != OrderStatusConfirmed || ctx.BL.Status != BLStatusSurrendered {
		return nil, errors.New(ErrInvalidBLStatus)
	}
	return ctx, nil
}
