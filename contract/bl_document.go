package main

import (
	"errors"
	"reflect"
)

func createBLDocument(b *BillOfLading, v *BLVersion, ctx *IdempotencyContext, tx *TransactionInfo) error {
	d := TradeDocument{DocumentID: b.DocumentID, DocumentType: DocumentTypeBillOfLading, OrderID: b.OrderID, ContractVersion: b.ContractVersion, LatestVersion: 1, EffectiveVersion: 1, Revision: 1, CreatorID: b.CarrierID, CreatedAt: tx.Timestamp, UpdatedAt: tx.Timestamp}
	f := DocumentVersion{DocumentID: d.DocumentID, Version: 1, DocumentFile: v.DocumentFile, Status: DocumentStatusApproved, CreatorID: b.CarrierID, CreatedAt: tx.Timestamp, SubmitterID: b.CarrierID, SubmittedAt: tx.Timestamp, ReviewerID: b.CarrierID, ReviewedAt: tx.Timestamp, UpdatedAt: tx.Timestamp}
	h := DocumentHistory{DocumentID: d.DocumentID, DocumentVersion: 1, Revision: 1, Action: "IssueBL", OperatorID: b.CarrierID, OperatorRole: RoleCarrier, NewStatus: DocumentStatusApproved, NewFile: v.DocumentFile, RequestID: ctx.RequestID, TxID: tx.TxID, Timestamp: tx.Timestamp}
	for _, x := range []struct {
		k, f string
		v    interface{}
	}{{KeyDocument, d.DocumentID, &d}, {KeyDocumentVersion, versionField(d.DocumentID, 1), &f}, {KeyDocumentHistory, versionField(d.DocumentID, 1), &h}, {KeyOrderDocumentIndex, d.OrderID + ":" + d.DocumentID, d.DocumentID}, {KeyContractDocumentIndex, versionField(d.OrderID, d.ContractVersion) + ":" + d.DocumentID, d.DocumentID}, {KeyBLDocumentUnique, d.DocumentID, b.BLID}} {
		if e := createJSONState(x.k, x.f, x.v); e != nil {
			return e
		}
	}
	return nil
}
func appendBLDocumentVersion(d *TradeDocument, b *BillOfLading, old, v *BLVersion, a *BLAmendment, ctx *IdempotencyContext, tx *TransactionInfo) error {
	f := DocumentVersion{DocumentID: d.DocumentID, Version: v.Version, DocumentFile: v.DocumentFile, Status: DocumentStatusApproved, CreatorID: b.CarrierID, CreatedAt: a.AppliedAt, SubmitterID: b.CarrierID, SubmittedAt: a.AppliedAt, ReviewerID: b.ExporterID, ReviewReason: a.ReviewReason, ReviewedAt: tx.Timestamp, UpdatedAt: tx.Timestamp}
	oldFile := old.DocumentFile
	h := DocumentHistory{DocumentID: d.DocumentID, DocumentVersion: v.Version, Revision: v.Version, Action: "ApproveBLAmendment", OperatorID: b.ExporterID, OperatorRole: RoleExporter, OldStatus: DocumentStatusApproved, NewStatus: DocumentStatusApproved, OldFile: &oldFile, NewFile: v.DocumentFile, Reason: a.ReviewReason, RequestID: ctx.RequestID, TxID: tx.TxID, Timestamp: tx.Timestamp}
	if e := createJSONState(KeyDocumentVersion, versionField(d.DocumentID, v.Version), &f); e != nil {
		return e
	}
	if e := createJSONState(KeyDocumentHistory, versionField(d.DocumentID, v.Version), &h); e != nil {
		return e
	}
	d.LatestVersion = v.Version
	d.EffectiveVersion = v.Version
	d.Revision = v.Version
	d.UpdatedAt = tx.Timestamp
	return writeJSONState(KeyDocument, d.DocumentID, d)
}

// 校验提单版本及已批准单证
func checkBLDocumentVersion(o *TradeOrder, b *BillOfLading, d *TradeDocument, lc *LCVersion, n int64) (*BLVersion, *DocumentVersion, error) {
	bad := errors.New(ErrStateCorrupted)
	bv, e := loadBLVersion(b, n)
	if e != nil {
		return nil, nil, e
	}
	v, e := checkedDocumentVersion(d, n)
	if e != nil {
		return nil, nil, e
	}
	if !validBLStoredData(bv.BLBusinessData, bv.DocumentFile, o, b.IssuedAt) || bv.OnBoardDate > lc.LatestShipmentAt || bv.DocumentFile != v.DocumentFile || v.Status != DocumentStatusApproved || v.CreatorID != b.CarrierID || v.SubmitterID != b.CarrierID || v.ReviewedAt != bv.CreatedAt || v.UpdatedAt != bv.CreatedAt {
		return nil, nil, bad
	}
	var h DocumentHistory
	ok, e := readJSONState(KeyDocumentHistory, versionField(d.DocumentID, n), &h)
	if e != nil {
		return nil, nil, e
	}
	if !ok || !validDocumentHistory(&h) || h.DocumentID != d.DocumentID || h.DocumentVersion != n || h.Revision != n || h.NewFile != bv.DocumentFile || h.Timestamp != bv.CreatedAt || h.TxID != bv.TxID {
		return nil, nil, bad
	}
	if n == 1 {
		if h.Action != "IssueBL" || h.OperatorID != b.CarrierID || v.ReviewerID != b.CarrierID || v.CreatedAt != b.IssuedAt || v.SubmittedAt != b.IssuedAt || v.ReviewReason != "" {
			return nil, nil, bad
		}
	} else {
		a, e := loadBLAmendment(b, bv.AmendmentID)
		if e != nil {
			return nil, nil, e
		}
		prev, e := loadBLVersion(b, n-1)
		if e != nil {
			return nil, nil, e
		}
		if a.Status != BLAmendmentApproved || a.BaseVersion != n-1 || a.NewVersion != n || !reflect.DeepEqual(a.ProposedData, bv.BLBusinessData) || a.ProposedFile != bv.DocumentFile || a.ReviewedAt != bv.CreatedAt || v.CreatedAt != a.AppliedAt || v.SubmittedAt != a.AppliedAt || v.ReviewerID != b.ExporterID || v.ReviewReason != a.ReviewReason || h.Action != "ApproveBLAmendment" || h.OperatorID != b.ExporterID || h.OldFile == nil || *h.OldFile != prev.DocumentFile || h.Reason != a.ReviewReason || prev.FileHash == bv.FileHash {
			return nil, nil, bad
		}
	}
	return bv, v, nil
}

// 校验提单关联单证详情
func checkBLDocumentDetail(o *TradeOrder, d *TradeDocument, b *BillOfLading, lc *LCVersion) (*DocumentDetailResult, error) {
	bad := errors.New(ErrStateCorrupted)
	id := b.BLID
	if !validBLFormalMaster(b, o) || b.DocumentID != d.DocumentID || d.DocumentType != DocumentTypeBillOfLading || d.OrderID != o.OrderID || d.ContractVersion != b.ContractVersion || d.LatestVersion != b.Version || d.EffectiveVersion != b.Version || d.Revision != b.Version || d.PendingVersion != 0 || d.CreatorID != b.CarrierID || d.CreatedAt != b.IssuedAt {
		return nil, bad
	}
	if e := validateCurrentOrderVersion(o); e != nil {
		return nil, e
	}
	for _, x := range [][3]string{{KeyOrderBLUnique, o.OrderID, id}, {KeyOrderBLIndex, o.OrderID + ":" + id, id}, {KeyOrderDocumentIndex, o.OrderID + ":" + d.DocumentID, d.DocumentID}, {KeyContractDocumentIndex, versionField(o.OrderID, d.ContractVersion) + ":" + d.DocumentID, d.DocumentID}, {KeyOrderLCUnique, o.OrderID, b.LCID}} {
		if e := blRequireIndex(x[0], x[1], x[2]); e != nil {
			return nil, e
		}
	}
	first, _, e := checkBLDocumentVersion(o, b, d, lc, 1)
	if e != nil {
		return nil, e
	}
	draft, e := loadBLDraft(b)
	if e != nil {
		return nil, e
	}
	if !reflect.DeepEqual(draft.BLBusinessData, first.BLBusinessData) || draft.DocumentFile != first.DocumentFile || draft.UpdatedAt > b.IssuedAt || !validBLStoredData(draft.BLBusinessData, draft.DocumentFile, o, draft.UpdatedAt) {
		return nil, bad
	}
	bv, v, e := checkBLDocumentVersion(o, b, d, lc, b.Version)
	if e != nil {
		return nil, e
	}
	if d.UpdatedAt != bv.CreatedAt {
		return nil, bad
	}
	var bh BLHistory
	ok, e := readJSONState(KeyBLHistory, versionField(b.BLID, b.Revision), &bh)
	if e != nil {
		return nil, e
	}
	if !ok || bh.BLID != b.BLID || bh.OrderID != b.OrderID || bh.Revision != b.Revision || bh.NewVersion != b.Version || bh.NewStatus != b.Status || bh.NewHolderID != b.HolderID || bh.NewConfirmationStatus != b.ConfirmationStatus || bh.NewDataHash != bv.DataHash || bh.Timestamp != b.UpdatedAt || validateID(bh.RequestID) != nil || bh.TxID == "" || validateID(bh.OperatorID) != nil {
		return nil, bad
	}
	if bh.Action == "IssueBL" {
		dh, e := blDraftHash(draft)
		if e != nil {
			return nil, e
		}
		var h DocumentHistory
		ok, e = readJSONState(KeyDocumentHistory, versionField(d.DocumentID, 1), &h)
		if e != nil {
			return nil, e
		}
		if !ok || b.Version != 1 || b.Status != BLStatusIssued || b.ConfirmationStatus != BLConfirmationPending || b.HolderID != b.ExporterID || b.TransferCount != 0 || blPendingError(b) != nil || b.UpdatedAt != b.IssuedAt || bh.OldVersion != 0 || bh.OldStatus != BLStatusDraft || bh.OldHolderID != "" || bh.OldConfirmationStatus != "" || bh.OldDataHash != dh || bh.OperatorID != b.CarrierID || bh.OperatorRole != RoleCarrier || bh.Reason != "" || bh.RequestID != h.RequestID || bh.TxID != bv.TxID || bh.AmendmentID != "" || bh.TransferID != "" || bh.SurrenderID != "" || bh.OldApplicationStatus != "" || bh.NewApplicationStatus != "" {
			return nil, bad
		}
	} else {
		if e = validateBLLatestHistory(b, bv, &bh); e != nil {
			return nil, e
		}
		if bh.Action == "ApproveBLAmendment" {
			var dh DocumentHistory
			ok, e := readJSONState(KeyDocumentHistory, versionField(d.DocumentID, b.Version), &dh)
			if e != nil {
				return nil, e
			}
			if !ok || dh.RequestID != bh.RequestID || dh.TxID != bh.TxID || dh.Reason != bh.Reason {
				return nil, bad
			}
		}
	}
	if b.PendingAmendmentID != "" {
		a, e := loadBLAmendment(b, b.PendingAmendmentID)
		if e != nil {
			return nil, e
		}
		if a.Status != BLAmendmentPending || a.BaseVersion != b.Version || !validBLStoredData(a.ProposedData, a.ProposedFile, o, b.IssuedAt) || a.ProposedData.OnBoardDate > lc.LatestShipmentAt || a.ProposedFile.FileHash == bv.FileHash {
			return nil, bad
		}
	}
	if b.PendingTransferID != "" {
		a, e := loadBLTransfer(b, b.PendingTransferID)
		if e != nil {
			return nil, e
		}
		if a.Status != BLTransferPending || a.BLVersion != b.Version || a.BLVersionHash != bv.DataHash || a.FromHolderID != b.HolderID || a.TransferNo != b.TransferCount+1 {
			return nil, bad
		}
	}
	if b.PendingSurrenderID != "" {
		a, e := loadBLSurrender(b, b.PendingSurrenderID)
		if e != nil {
			return nil, e
		}
		if a.Status != BLSurrenderPending || a.BLVersion != b.Version || a.BLVersionHash != bv.DataHash {
			return nil, bad
		}
	}
	return &DocumentDetailResult{Document: d, Latest: v, Effective: v, IsCurrentContract: true}, nil
}
