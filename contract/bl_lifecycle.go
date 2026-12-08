package main

import (
	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
	"encoding/json"
	"errors"
	"math"
)

type blLifecycleInput struct {
	BLWriteRequest
	id, reason, to string
	appRevision    int64
	transport      BLTransportInput
	file           DocumentFile
	payload        interface{}
}

func decodeBLLifecycle(m string) (x blLifecycleInput, e error) {
	switch m {
	case "AcceptBL", "ObjectBL":
		var r BLConfirmationRequest
		e = decodeRequest(&r)
		x.BLWriteRequest = r.BLWriteRequest
		x.reason = r.Reason
		x.payload = r
	case "ProposeBLAmendment":
		var r ProposeBLAmendmentRequest
		e = decodeRequest(&r)
		x.BLWriteRequest = r.BLWriteRequest
		x.id = r.AmendmentID
		x.reason = r.Reason
		x.transport = r.BLTransportInput
		x.file = r.DocumentFile
		x.payload = r
	case "ApproveBLAmendment", "RejectBLAmendment":
		var r BLAmendmentReviewRequest
		e = decodeRequest(&r)
		x.BLWriteRequest = r.BLWriteRequest
		x.id = r.AmendmentID
		x.reason = r.Reason
		x.appRevision = r.ExpectedApplicationRevision
		x.payload = r
	case "ProposeBLTransfer":
		var r ProposeBLTransferRequest
		e = decodeRequest(&r)
		x.BLWriteRequest = r.BLWriteRequest
		x.id = r.TransferID
		x.to = r.ToHolderID
		x.reason = r.Reason
		x.payload = r
	case "AcceptBLTransfer", "RejectBLTransfer", "WithdrawBLTransfer":
		var r BLTransferReviewRequest
		e = decodeRequest(&r)
		x.BLWriteRequest = r.BLWriteRequest
		x.id = r.TransferID
		x.reason = r.Reason
		x.appRevision = r.ExpectedApplicationRevision
		x.payload = r
	case "RequestBLSurrender":
		var r RequestBLSurrenderRequest
		e = decodeRequest(&r)
		x.BLWriteRequest = r.BLWriteRequest
		x.id = r.SurrenderID
		x.reason = r.Reason
		x.payload = r
	case "ApproveBLSurrender", "RejectBLSurrender", "WithdrawBLSurrender":
		var r BLSurrenderReviewRequest
		e = decodeRequest(&r)
		x.BLWriteRequest = r.BLWriteRequest
		x.id = r.SurrenderID
		x.reason = r.Reason
		x.appRevision = r.ExpectedApplicationRevision
		x.payload = r
	default:
		e = errors.New(ErrInvalidMethod)
	}
	return
}
func isBLLifecycleMethod(m string) bool {
	switch m {
	case "AcceptBL", "ObjectBL", "ProposeBLAmendment", "ApproveBLAmendment", "RejectBLAmendment", "ProposeBLTransfer", "AcceptBLTransfer", "RejectBLTransfer", "WithdrawBLTransfer", "RequestBLSurrender", "ApproveBLSurrender", "RejectBLSurrender", "WithdrawBLSurrender":
		return true
	}
	return false
}
func authorizeBLLifecycle(m string, c *Identity, o *TradeOrder) error {
	switch m {
	case "AcceptBL", "ObjectBL", "ApproveBLAmendment", "RejectBLAmendment":
		return requireOrderExporter(c, o)
	case "ProposeBLAmendment", "ApproveBLSurrender", "RejectBLSurrender":
		return requireOrderCarrier(c, o)
	case "RequestBLSurrender", "WithdrawBLSurrender":
		return requireOrderImporter(c, o)
	case "ProposeBLTransfer", "WithdrawBLTransfer":
		if requireOrderExporter(c, o) == nil || requireOrderBank(c, o) == nil {
			return nil
		}
	case "AcceptBLTransfer", "RejectBLTransfer":
		if requireOrderBank(c, o) == nil || requireOrderImporter(c, o) == nil {
			return nil
		}
	}
	return errors.New(ErrPermissionDenied)
}
func (c *CrossBorderTradeContract) blLifecycle(m string) protogo.Response {
	d, e := executeBLLifecycle(m)
	if e != nil {
		return sdk.Error(e.Error())
	}
	return sdk.Success(d)
}
func executeBLLifecycle(m string) ([]byte, error) {
	x, e := decodeBLLifecycle(m)
	if e != nil {
		return nil, e
	}
	if validateID(x.BLID) != nil || validateID(x.OrderID) != nil || x.ExpectedRevision < 1 || ((m != "AcceptBL" && m != "ObjectBL") && validateID(x.id) != nil) {
		return nil, errors.New(ErrInvalidArgument)
	}
	c, e := getCallerIdentity()
	if e != nil {
		return nil, e
	}
	o, e := loadOrder(x.OrderID)
	if e != nil {
		return nil, e
	}
	if e = authorizeBLLifecycle(m, c, o); e != nil {
		return nil, e
	}
	ctx, e := newIdempotencyContext(c, x.RequestID, m, x.OrderID, x.payload)
	if e != nil {
		return nil, e
	}
	if data, replay, e := checkIdempotency(ctx); e != nil {
		return nil, e
	} else if replay {
		var r BLOperationResult
		if json.Unmarshal(data, &r) != nil || r.BLID != x.BLID || x.ExpectedRevision == math.MaxInt64 || r.Revision != x.ExpectedRevision+1 || (x.id != "" && x.id != r.AmendmentID && x.id != r.TransferID && x.id != r.SurrenderID) || ((r.AmendmentRevision == 2 || r.TransferRevision == 2 || r.SurrenderRevision == 2) && x.appRevision != 1) {
			return nil, errors.New(ErrStateCorrupted)
		}
		if r.Status == BLStatusIssued && r.HolderID != []string{o.ExporterID, o.BankID, o.ImporterID}[r.TransferCount] {
			return nil, errors.New(ErrStateCorrupted)
		}
		if r.TransferID != "" || r.SurrenderID != "" {
			b, err := loadBL(r.BLID)
			if err != nil {
				return nil, blLinkedError(err)
			}
			h, err := queryBLHistoryRecord(b, r.Revision)
			if err != nil {
				return nil, blLinkedError(err)
			}
			if h.Action != m || h.RequestID != ctx.RequestID || h.OperatorID != c.IdentityID || h.TxID != r.TxID {
				return nil, tradeCorrupted()
			}
			linked, err := loadOrderBLContext(o)
			if err != nil {
				return nil, blLinkedError(err)
			}
			if linked.BL.BLID != b.BLID || r.Revision > linked.BL.Revision {
				return nil, tradeCorrupted()
			}
			if linked.BL.TransferCount == 0 {
				if err = auditBLHistory(o, linked.BL, linked); err != nil {
					return nil, blLinkedError(err)
				}
			}
		}

		return data, nil
	}
	if e = requireOrderStatus(o, OrderStatusConfirmed); e != nil {
		return nil, e
	}
	b, e := loadBL(x.BLID)
	if e != nil {
		return nil, e
	}
	if b.OrderID != o.OrderID {
		return nil, errors.New(ErrPermissionDenied)
	}
	if b.Status != BLStatusIssued {
		return nil, errors.New(ErrInvalidBLStatus)
	}
	if !validBLFormalMaster(b, o) || b.Revision == math.MaxInt64 {
		return nil, errors.New(ErrStateCorrupted)
	}
	if x.ExpectedRevision != b.Revision {
		return nil, errors.New(ErrRevisionConflict)
	}
	linked, e := loadOrderBLContext(o)
	if e != nil {
		return nil, e
	}
	if linked.BL.BLID != b.BLID {
		return nil, errors.New(ErrStateCorrupted)
	}
	b, d, v := linked.BL, linked.Document.Document, linked.Effective
	tx, e := getTransactionInfo()
	if e != nil {
		return nil, e
	}
	if tx.Timestamp < b.UpdatedAt || tx.Timestamp < o.UpdatedAt {
		return nil, errors.New(ErrStateCorrupted)
	}
	if e = blAbsent(KeyBLHistory, versionField(b.BLID, b.Revision+1), ErrStateCorrupted); e != nil {
		return nil, e
	}
	required := m == "ObjectBL" || m == "ProposeBLAmendment" || m == "RejectBLAmendment" || m == "RejectBLTransfer" || m == "WithdrawBLTransfer" || m == "RejectBLSurrender" || m == "WithdrawBLSurrender"
	if e = validateReason(x.reason, required); e != nil {
		return nil, e
	}
	old := *b
	h := BLHistory{BLID: b.BLID, OrderID: b.OrderID, Revision: b.Revision + 1, Action: m, OldVersion: b.Version, NewVersion: b.Version, OldStatus: b.Status, NewStatus: b.Status, OldConfirmationStatus: b.ConfirmationStatus, OldHolderID: b.HolderID, OldDataHash: v.DataHash, NewDataHash: v.DataHash, OperatorID: c.IdentityID, OperatorRole: c.Role, Reason: x.reason, RequestID: ctx.RequestID, TxID: tx.TxID, Timestamp: tx.Timestamp}
	r := BLOperationResult{}
	switch m {
	case "AcceptBL", "ObjectBL":
		if e = blPendingError(b); e != nil {
			return nil, e
		}
		if b.TransferCount != 0 || b.HolderID != b.ExporterID {
			return nil, errors.New(ErrBLContentLocked)
		}
		if m == "AcceptBL" {
			if b.ConfirmationStatus != BLConfirmationPending && b.ConfirmationStatus != BLConfirmationObjected {
				return nil, errors.New(ErrInvalidBLConfirmationStatus)
			}
			b.ConfirmationStatus = BLConfirmationAccepted
		} else {
			if b.ConfirmationStatus != BLConfirmationPending {
				return nil, errors.New(ErrInvalidBLConfirmationStatus)
			}
			b.ConfirmationStatus = BLConfirmationObjected
		}
		b.ConfirmationReason = x.reason
		b.ConfirmedAt = tx.Timestamp
	case "ProposeBLAmendment", "ApproveBLAmendment", "RejectBLAmendment":
		e = applyBLAmendment(m, x, b, o, v, d, ctx, tx, &h, &r)
	case "ProposeBLTransfer", "AcceptBLTransfer", "RejectBLTransfer", "WithdrawBLTransfer":
		e = applyBLTransfer(m, x, b, v, c, tx, &h, &r)
	case "RequestBLSurrender", "ApproveBLSurrender", "RejectBLSurrender", "WithdrawBLSurrender":
		e = applyBLSurrender(m, x, b, v, c, tx, &h, &r)
	}
	if e != nil {
		return nil, e
	}
	b.Revision = old.Revision + 1
	b.UpdatedAt = tx.Timestamp
	h.NewVersion = b.Version
	h.NewStatus = b.Status
	h.NewConfirmationStatus = b.ConfirmationStatus
	h.NewHolderID = b.HolderID
	if e = writeJSONState(KeyBL, b.BLID, b); e != nil {
		return nil, e
	}
	if e = createJSONState(KeyBLHistory, versionField(b.BLID, b.Revision), &h); e != nil {
		return nil, e
	}
	r.OrderID = b.OrderID
	r.BLID = b.BLID
	r.ContractVersion = b.ContractVersion
	r.LCID = b.LCID
	r.LCVersion = b.LCVersion
	r.DocumentID = b.DocumentID
	r.Status = b.Status
	r.ConfirmationStatus = b.ConfirmationStatus
	r.Version = b.Version
	r.Revision = b.Revision
	r.HolderID = b.HolderID
	r.TransferCount = b.TransferCount
	r.OrderRevision = o.Revision
	r.RequestID = ctx.RequestID
	r.TxID = tx.TxID
	return saveBLLifecycleResult(ctx, &r, tx)
}
