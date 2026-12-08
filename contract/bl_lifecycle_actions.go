package main

import (
	"errors"
	"math"
)

func applyBLAmendment(m string, x blLifecycleInput, b *BillOfLading, o *TradeOrder, v *BLVersion, d *TradeDocument, ctx *IdempotencyContext, tx *TransactionInfo, h *BLHistory, r *BLOperationResult) error {
	if b.TransferCount != 0 || b.HolderID != b.ExporterID {
		return errors.New(ErrBLContentLocked)
	}
	var a *BLAmendment
	create := m == "ProposeBLAmendment"
	lc, e := loadLCVersion(b.LCID, b.LCVersion)
	if e != nil {
		return e
	}
	if create {
		if e = blPendingError(b); e != nil {
			return e
		}
		if e = blNewApplication(KeyBLAmendment, KeyBLAmendmentIndex, x.id, b.BLID, ErrBLAmendmentAlreadyExists); e != nil {
			return e
		}
		if e = normalizeBLTransport(&x.transport, o, b.IssuedAt); e != nil {
			return e
		}
		if x.transport.OnBoardDate > lc.LatestShipmentAt {
			return errors.New(ErrBLShipmentDeadlineExceeded)
		}
		if e = validateBLAmendmentAgainstTradeFacts(o, b, x.transport); e != nil {
			return e
		}
		if e = normalizeBLFile(&x.file); e != nil {
			return e
		}
		if x.file.FileHash == v.FileHash {
			return errors.New(ErrBLFileUnchanged)
		}
		a = &BLAmendment{AmendmentID: x.id, BLID: b.BLID, OrderID: b.OrderID, BaseVersion: b.Version, Revision: 1, ProposedData: BLBusinessData{GoodsName: o.GoodsName, GoodsDesc: o.GoodsDesc, Quantity: o.Quantity, QuantityUnit: o.QuantityUnit, BLTransportInput: x.transport}, ProposedFile: x.file, Status: BLAmendmentPending, ApplicantID: b.CarrierID, ApplyReason: x.reason, AppliedAt: tx.Timestamp, UpdatedAt: tx.Timestamp}
		b.PendingAmendmentID = a.AmendmentID
	} else {
		a, e = loadBLAmendment(b, x.id)
		if e != nil {
			return e
		}
		if a.Status != BLAmendmentPending || b.PendingAmendmentID != a.AmendmentID {
			return errors.New(ErrInvalidBLAmendmentStatus)
		}
		if x.appRevision != a.Revision {
			return errors.New(ErrRevisionConflict)
		}
		if a.BaseVersion != b.Version || !validBLStoredData(a.ProposedData, a.ProposedFile, o, b.IssuedAt) || a.ProposedData.OnBoardDate > lc.LatestShipmentAt || a.ProposedFile.FileHash == v.FileHash {
			return errors.New(ErrStateCorrupted)
		}
		h.OldApplicationStatus = a.Status
		a.Revision++
		a.ReviewerID = b.ExporterID
		a.ReviewReason = x.reason
		a.ReviewedAt = tx.Timestamp
		a.UpdatedAt = tx.Timestamp
		b.PendingAmendmentID = ""
		if m == "ApproveBLAmendment" {
			if e = validateBLAmendmentAgainstTradeFacts(o, b, a.ProposedData.BLTransportInput); e != nil {
				return e
			}
			if b.Version == math.MaxInt64 {
				return errors.New(ErrStateCorrupted)
			}
			a.Status = BLAmendmentApproved
			a.NewVersion = b.Version + 1
			for _, p := range [][2]string{{KeyBLVersion, versionField(b.BLID, a.NewVersion)}, {KeyDocumentVersion, versionField(b.DocumentID, a.NewVersion)}, {KeyDocumentHistory, versionField(b.DocumentID, a.NewVersion)}} {
				if e = blAbsent(p[0], p[1], ErrStateCorrupted); e != nil {
					return e
				}
			}
			nv := *v
			nv.Version = a.NewVersion
			nv.DocumentVersion = nv.Version
			nv.AmendmentID = a.AmendmentID
			nv.BLBusinessData = a.ProposedData
			nv.DocumentFile = a.ProposedFile
			nv.CreatedAt = tx.Timestamp
			nv.OperatorID = b.ExporterID
			nv.Operation = m
			nv.TxID = tx.TxID
			nv.DataHash, e = blVersionHash(nv)
			if e != nil {
				return e
			}
			if e = createJSONState(KeyBLVersion, versionField(b.BLID, nv.Version), &nv); e != nil {
				return e
			}
			if e = appendBLDocumentVersion(d, b, v, &nv, a, ctx, tx); e != nil {
				return e
			}
			b.Version = nv.Version
			b.ConfirmationStatus = BLConfirmationAccepted
			b.ConfirmationReason = x.reason
			b.ConfirmedAt = tx.Timestamp
			h.NewDataHash = nv.DataHash
		} else {
			a.Status = BLAmendmentRejected
		}
	}
	h.AmendmentID = a.AmendmentID
	h.NewApplicationStatus = a.Status
	r.AmendmentID = a.AmendmentID
	r.AmendmentStatus = a.Status
	r.AmendmentRevision = a.Revision
	return blSaveApplication(KeyBLAmendment, KeyBLAmendmentIndex, a.AmendmentID, b.BLID, a, create)
}
func applyBLTransfer(m string, x blLifecycleInput, b *BillOfLading, v *BLVersion, c *Identity, tx *TransactionInfo, h *BLHistory, r *BLOperationResult) error {
	if b.ConfirmationStatus != BLConfirmationAccepted {
		return errors.New(ErrBLNotAccepted)
	}
	var a *BLTransfer
	var e error
	create := m == "ProposeBLTransfer"
	if create {
		if b.HolderID != c.IdentityID {
			return errors.New(ErrBLNotHolder)
		}
		if e = blPendingError(b); e != nil {
			return e
		}
		var settlement *SettlementReceipt
		from, to, kind, no := b.ExporterID, b.BankID, BLTransferExporterToBank, int64(1)
		switch b.TransferCount {
		case 0:
			if x.to != b.BankID {
				return errors.New(ErrInvalidBLTransferPath)
			}
		case 1:
			if x.to != b.ImporterID {
				return errors.New(ErrInvalidBLTransferPath)
			}
			settlement, e = requireSettlementForBLTransfer(b, v, tx.Timestamp)
			if e != nil {
				return e
			}
			from, to, kind, no = b.BankID, b.ImporterID, BLTransferBankToImporter, 2
		default:
			return errors.New(ErrInvalidBLTransferPath)
		}
		if e = blNewApplication(KeyBLTransfer, KeyBLTransferIndex, x.id, b.BLID, ErrBLTransferAlreadyExists); e != nil {
			return e
		}
		a = &BLTransfer{TransferID: x.id, BLID: b.BLID, OrderID: b.OrderID, BLVersion: v.Version, BLVersionHash: v.DataHash, TransferNo: no, FromHolderID: from, ToHolderID: to, TransferType: kind, Status: BLTransferPending, Revision: 1, ApplyReason: x.reason, AppliedAt: tx.Timestamp, UpdatedAt: tx.Timestamp}
		if settlement != nil {
			a.SettlementID = settlement.SettlementID
			a.SettlementHash = settlement.DataHash
		}
		b.PendingTransferID = a.TransferID
	} else {
		a, e = loadBLTransfer(b, x.id)
		if e != nil {
			return e
		}
		if m == "WithdrawBLTransfer" {
			if c.IdentityID != a.FromHolderID {
				return errors.New(ErrPermissionDenied)
			}
		} else if c.IdentityID != a.ToHolderID {
			return errors.New(ErrPermissionDenied)
		}
		if a.Status != BLTransferPending || b.PendingTransferID != a.TransferID {
			return errors.New(ErrInvalidBLTransferStatus)
		}
		if a.Revision != x.appRevision {
			return errors.New(ErrRevisionConflict)
		}
		if a.BLVersion != v.Version || a.BLVersionHash != v.DataHash || a.FromHolderID != b.HolderID || a.TransferNo != b.TransferCount+1 {
			return errors.New(ErrStateCorrupted)
		}
		if e = validateBLTransferSettlement(b, v, a); e != nil {
			return e
		}
		h.OldApplicationStatus = a.Status
		a.Revision++
		a.UpdatedAt = tx.Timestamp
		b.PendingTransferID = ""
		switch m {
		case "AcceptBLTransfer":
			a.Status = BLTransferAccepted
			b.HolderID = a.ToHolderID
			b.TransferCount++
		case "RejectBLTransfer":
			a.Status = BLTransferRejected
		case "WithdrawBLTransfer":
			a.Status = BLTransferWithdrawn
			a.WithdrawReason = x.reason
			a.WithdrawnAt = tx.Timestamp
		}
		if m != "WithdrawBLTransfer" {
			a.ReviewerID = c.IdentityID
			a.ReviewReason = x.reason
			a.ReviewedAt = tx.Timestamp
		}
	}
	h.TransferID = a.TransferID
	h.NewApplicationStatus = a.Status
	r.TransferID = a.TransferID
	r.TransferStatus = a.Status
	r.TransferRevision = a.Revision
	return blSaveApplication(KeyBLTransfer, KeyBLTransferIndex, a.TransferID, b.BLID, a, create)
}
func applyBLSurrender(m string, x blLifecycleInput, b *BillOfLading, v *BLVersion, c *Identity, tx *TransactionInfo, h *BLHistory, r *BLOperationResult) error {
	if b.ConfirmationStatus != BLConfirmationAccepted {
		return errors.New(ErrBLNotAccepted)
	}
	if b.TransferCount != 2 || b.HolderID != b.ImporterID {
		return errors.New(ErrBLNotHolder)
	}
	var a *BLSurrender
	var e error
	create := m == "RequestBLSurrender"
	if create {
		if e = blPendingError(b); e != nil {
			return e
		}
		if e = blNewApplication(KeyBLSurrender, KeyBLSurrenderIndex, x.id, b.BLID, ErrBLSurrenderAlreadyExists); e != nil {
			return e
		}
		a = &BLSurrender{SurrenderID: x.id, BLID: b.BLID, OrderID: b.OrderID, BLVersion: v.Version, BLVersionHash: v.DataHash, HolderID: b.ImporterID, CarrierID: b.CarrierID, Status: BLSurrenderPending, Revision: 1, ApplyReason: x.reason, AppliedAt: tx.Timestamp, UpdatedAt: tx.Timestamp}
		b.PendingSurrenderID = a.SurrenderID
	} else {
		a, e = loadBLSurrender(b, x.id)
		if e != nil {
			return e
		}
		if a.Status != BLSurrenderPending || b.PendingSurrenderID != a.SurrenderID {
			return errors.New(ErrInvalidBLSurrenderStatus)
		}
		if x.appRevision != a.Revision {
			return errors.New(ErrRevisionConflict)
		}
		if a.BLVersion != v.Version || a.BLVersionHash != v.DataHash {
			return errors.New(ErrStateCorrupted)
		}
		h.OldApplicationStatus = a.Status
		a.Revision++
		a.UpdatedAt = tx.Timestamp
		b.PendingSurrenderID = ""
		switch m {
		case "ApproveBLSurrender":
			a.Status = BLSurrenderApproved
			b.Status = BLStatusSurrendered
			b.HolderID = ""
			b.SurrenderedAt = tx.Timestamp
		case "RejectBLSurrender":
			a.Status = BLSurrenderRejected
		case "WithdrawBLSurrender":
			a.Status = BLSurrenderWithdrawn
			a.WithdrawReason = x.reason
			a.WithdrawnAt = tx.Timestamp
		}
		if m != "WithdrawBLSurrender" {
			a.ReviewerID = c.IdentityID
			a.ReviewReason = x.reason
			a.ReviewedAt = tx.Timestamp
		}
	}
	h.SurrenderID = a.SurrenderID
	h.NewApplicationStatus = a.Status
	r.SurrenderID = a.SurrenderID
	r.SurrenderStatus = a.Status
	r.SurrenderRevision = a.Revision
	return blSaveApplication(KeyBLSurrender, KeyBLSurrenderIndex, a.SurrenderID, b.BLID, a, create)
}
