package main

import (
	"encoding/json"
	"errors"
)

func validBLLifecycleReplay(m string, r *BLOperationResult) bool {
	if r == nil {
		return false
	}
	if validateID(r.BLID) != nil || validateID(r.LCID) != nil || validateID(r.DocumentID) != nil || r.LCVersion < 1 || r.ContractVersion < 1 || r.Version < 1 || r.Revision <= r.Version || r.OrderRevision < 1 || r.TransferCount < 0 || r.TransferCount > 2 {
		return false
	}
	if r.ConfirmationStatus != BLConfirmationPending && r.ConfirmationStatus != BLConfirmationObjected && r.ConfirmationStatus != BLConfirmationAccepted {
		return false
	}
	if (r.TransferCount > 0 || r.Version > 1) && r.ConfirmationStatus != BLConfirmationAccepted {
		return false
	}
	if m == "ApproveBLSurrender" {
		if r.Status != BLStatusSurrendered || r.HolderID != "" || r.TransferCount != 2 {
			return false
		}
	} else if r.Status != BLStatusIssued || validateID(r.HolderID) != nil {
		return false
	}
	a, t, s := r.AmendmentID != "", r.TransferID != "", r.SurrenderID != ""
	if (!a && (r.AmendmentStatus != "" || r.AmendmentRevision != 0)) || (!t && (r.TransferStatus != "" || r.TransferRevision != 0)) || (!s && (r.SurrenderStatus != "" || r.SurrenderRevision != 0)) {
		return false
	}
	switch m {
	case "AcceptBL", "ObjectBL":
		return !a && !t && !s && r.TransferCount == 0 && ((m == "AcceptBL" && r.ConfirmationStatus == BLConfirmationAccepted) || (m == "ObjectBL" && r.ConfirmationStatus == BLConfirmationObjected))
	case "ProposeBLAmendment", "ApproveBLAmendment", "RejectBLAmendment":
		if !a || t || s || validateID(r.AmendmentID) != nil || r.TransferCount != 0 {
			return false
		}
		switch m {
		case "ProposeBLAmendment":
			return r.AmendmentStatus == BLAmendmentPending && r.AmendmentRevision == 1
		case "ApproveBLAmendment":
			return r.AmendmentStatus == BLAmendmentApproved && r.AmendmentRevision == 2 && r.Version > 1 && r.ConfirmationStatus == BLConfirmationAccepted
		case "RejectBLAmendment":
			return r.AmendmentStatus == BLAmendmentRejected && r.AmendmentRevision == 2
		}
	case "ProposeBLTransfer", "AcceptBLTransfer", "RejectBLTransfer", "WithdrawBLTransfer":
		if a || !t || s || validateID(r.TransferID) != nil || r.ConfirmationStatus != BLConfirmationAccepted {
			return false
		}
		switch m {
		case "ProposeBLTransfer":
			return r.TransferStatus == BLTransferPending && r.TransferRevision == 1 && r.TransferCount <= 1
		case "AcceptBLTransfer":
			return r.TransferStatus == BLTransferAccepted && r.TransferRevision == 2 && r.TransferCount >= 1 && r.TransferCount <= 2
		case "RejectBLTransfer":
			return r.TransferStatus == BLTransferRejected && r.TransferRevision == 2 && r.TransferCount <= 1
		case "WithdrawBLTransfer":
			return r.TransferStatus == BLTransferWithdrawn && r.TransferRevision == 2 && r.TransferCount <= 1
		}
	case "RequestBLSurrender", "ApproveBLSurrender", "RejectBLSurrender", "WithdrawBLSurrender":
		if a || t || !s || validateID(r.SurrenderID) != nil || r.TransferCount != 2 || r.ConfirmationStatus != BLConfirmationAccepted {
			return false
		}
		switch m {
		case "RequestBLSurrender":
			return r.SurrenderStatus == BLSurrenderPending && r.SurrenderRevision == 1
		case "ApproveBLSurrender":
			return r.SurrenderStatus == BLSurrenderApproved && r.SurrenderRevision == 2
		case "RejectBLSurrender":
			return r.SurrenderStatus == BLSurrenderRejected && r.SurrenderRevision == 2
		case "WithdrawBLSurrender":
			return r.SurrenderStatus == BLSurrenderWithdrawn && r.SurrenderRevision == 2
		}
	}
	return false
}
func saveBLLifecycleResult(ctx *IdempotencyContext, r *BLOperationResult, tx *TransactionInfo) ([]byte, error) {
	if ctx == nil || r == nil || tx == nil || !validBLLifecycleReplay(ctx.Method, r) || r.OrderID != ctx.OrderID || r.RequestID != ctx.RequestID || r.TxID != tx.TxID || tx.TxID == "" || tx.Timestamp <= 0 {
		return nil, errors.New(ErrStateCorrupted)
	}
	data, e := json.Marshal(r)
	if e != nil {
		return nil, e
	}
	if e = createRequestRecord(&OrderRequestRecord{RequestID: ctx.RequestID, CallerID: ctx.CallerID, Method: ctx.Method, OrderID: ctx.OrderID, PayloadHash: ctx.PayloadHash, Result: string(data), TxID: tx.TxID, CreatedAt: tx.Timestamp}); e != nil {
		return nil, e
	}
	return data, nil
}
