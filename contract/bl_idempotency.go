package main

import "encoding/json"

func isBLWriteMethod(m string) bool {
	if isBLLifecycleMethod(m) {
		return true
	}
	switch m {
	case "CreateBLDraft", "UpdateBLDraft", "WithdrawBLDraft", "IssueBL":
		return true
	}
	return false
}
func validBLReplay(m string, r *BLOperationResult) bool {
	if r == nil {
		return false
	}
	if isBLLifecycleMethod(m) {
		return validBLLifecycleReplay(m, r)
	}
	if validateID(r.BLID) != nil || r.ContractVersion < 1 || r.Revision < 1 || r.OrderRevision < 1 || r.TransferCount != 0 || r.AmendmentID != "" || r.AmendmentStatus != "" || r.AmendmentRevision != 0 || r.TransferID != "" || r.TransferStatus != "" || r.TransferRevision != 0 || r.SurrenderID != "" || r.SurrenderStatus != "" || r.SurrenderRevision != 0 {
		return false
	}
	if m == "IssueBL" {
		return r.Status == BLStatusIssued && r.Version == 1 && r.Revision > 1 && r.ConfirmationStatus == BLConfirmationPending && validateID(r.HolderID) == nil && validateID(r.DocumentID) == nil && validateID(r.LCID) == nil && r.LCVersion > 0
	}
	if r.Version != 0 || r.HolderID != "" || r.DocumentID != "" || r.LCID != "" || r.LCVersion != 0 || r.ConfirmationStatus != "" {
		return false
	}
	switch m {
	case "CreateBLDraft":
		return r.Status == BLStatusDraft && r.Revision == 1
	case "UpdateBLDraft":
		return r.Status == BLStatusDraft && r.Revision > 1
	case "WithdrawBLDraft":
		return r.Status == BLStatusWithdrawn && r.Revision > 1
	}
	return false
}
func saveBLResult(ctx *IdempotencyContext, b *BillOfLading, o *TradeOrder, tx *TransactionInfo) ([]byte, error) {
	r := BLOperationResult{OrderID: b.OrderID, BLID: b.BLID, ContractVersion: b.ContractVersion, LCID: b.LCID, LCVersion: b.LCVersion, DocumentID: b.DocumentID, Status: b.Status, ConfirmationStatus: b.ConfirmationStatus, Version: b.Version, Revision: b.Revision, HolderID: b.HolderID, OrderRevision: o.Revision, RequestID: ctx.RequestID, TxID: tx.TxID}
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
