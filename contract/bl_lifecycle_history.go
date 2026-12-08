package main

import "errors"

// 校验提单最近一次状态变更
func validateBLLatestHistory(b *BillOfLading, v *BLVersion, h *BLHistory) error {
	if h.Action == "DeliverGoods" {
		return checkBLDeliveryHistory(b, v, h)
	}
	bad := errors.New(ErrStateCorrupted)
	if h.OldStatus != BLStatusIssued || h.OldVersion < 1 || validatePDFHash(h.OldDataHash) != nil || validateID(h.OldHolderID) != nil || validateReason(h.Reason, false) != nil {
		return bad
	}
	if h.Action != "ApproveBLAmendment" && (h.OldVersion != h.NewVersion || h.OldDataHash != h.NewDataHash) {
		return bad
	}
	if h.Action != "ApproveBLSurrender" && h.NewStatus != BLStatusIssued {
		return bad
	}
	if h.Action != "AcceptBLTransfer" && h.Action != "ApproveBLSurrender" && h.OldHolderID != h.NewHolderID {
		return bad
	}
	if h.Action != "AcceptBL" && h.Action != "ObjectBL" && h.Action != "ApproveBLAmendment" && h.OldConfirmationStatus != h.NewConfirmationStatus {
		return bad
	}
	switch h.OldConfirmationStatus {
	case BLConfirmationPending, BLConfirmationObjected, BLConfirmationAccepted:
	default:
		return bad
	}
	switch h.Action {
	case "AcceptBL", "ObjectBL":
		if h.AmendmentID != "" || h.TransferID != "" || h.SurrenderID != "" || h.OldApplicationStatus != "" || h.NewApplicationStatus != "" || h.OperatorID != b.ExporterID || h.OperatorRole != RoleExporter || b.TransferCount != 0 || b.ConfirmedAt != h.Timestamp || b.ConfirmationReason != h.Reason || blPendingError(b) != nil {
			return bad
		}
		if h.Action == "AcceptBL" {
			if b.ConfirmationStatus != BLConfirmationAccepted || (h.OldConfirmationStatus != BLConfirmationPending && h.OldConfirmationStatus != BLConfirmationObjected) {
				return bad
			}
		} else if b.ConfirmationStatus != BLConfirmationObjected || h.OldConfirmationStatus != BLConfirmationPending || validateReason(h.Reason, true) != nil {
			return bad
		}
	case "ProposeBLAmendment", "ApproveBLAmendment", "RejectBLAmendment":
		if h.TransferID != "" || h.SurrenderID != "" || validateID(h.AmendmentID) != nil || b.TransferCount != 0 {
			return bad
		}
		a, e := loadBLAmendment(b, h.AmendmentID)
		if e != nil {
			return e
		}
		if h.NewApplicationStatus != a.Status || a.UpdatedAt != h.Timestamp {
			return bad
		}
		if h.Action == "ProposeBLAmendment" {
			if h.OperatorID != b.CarrierID || h.OperatorRole != RoleCarrier || a.Status != BLAmendmentPending || b.PendingAmendmentID != a.AmendmentID || h.OldApplicationStatus != "" || h.Reason != a.ApplyReason || a.BaseVersion != v.Version {
				return bad
			}
		} else {
			if h.OperatorID != b.ExporterID || h.OperatorRole != RoleExporter || h.OldApplicationStatus != BLAmendmentPending || h.Reason != a.ReviewReason || blPendingError(b) != nil {
				return bad
			}
			if h.Action == "ApproveBLAmendment" {
				if a.Status != BLAmendmentApproved || a.NewVersion != v.Version || h.OldVersion != v.Version-1 || v.AmendmentID != a.AmendmentID || b.ConfirmationStatus != BLConfirmationAccepted || b.ConfirmedAt != h.Timestamp || b.ConfirmationReason != h.Reason || v.TxID != h.TxID {
					return bad
				}
				old, e := loadBLVersion(b, h.OldVersion)
				if e != nil {
					return e
				}
				if old.DataHash != h.OldDataHash {
					return bad
				}
			} else if a.Status != BLAmendmentRejected || a.BaseVersion != v.Version {
				return bad
			}
		}
	case "ProposeBLTransfer", "AcceptBLTransfer", "RejectBLTransfer", "WithdrawBLTransfer":
		if h.AmendmentID != "" || h.SurrenderID != "" || validateID(h.TransferID) != nil {
			return bad
		}
		a, e := loadBLTransfer(b, h.TransferID)
		if e != nil {
			return e
		}
		if a.Status != h.NewApplicationStatus || a.UpdatedAt != h.Timestamp || a.BLVersion != v.Version || a.BLVersionHash != v.DataHash || h.OldHolderID != a.FromHolderID || b.ConfirmationStatus != BLConfirmationAccepted {
			return bad
		}
		fromRole, toRole := RoleExporter, RoleBank
		if a.TransferNo == 2 {
			fromRole, toRole = RoleBank, RoleImporter
		}
		if h.Action == "ProposeBLTransfer" {
			if a.Status != BLTransferPending || h.OldApplicationStatus != "" || b.PendingTransferID != a.TransferID || h.OperatorID != a.FromHolderID || h.OperatorRole != fromRole || h.Reason != a.ApplyReason || a.TransferNo != b.TransferCount+1 {
				return bad
			}
		} else {
			if h.OldApplicationStatus != BLTransferPending || blPendingError(b) != nil {
				return bad
			}
			switch h.Action {
			case "AcceptBLTransfer":
				if a.Status != BLTransferAccepted || h.OperatorID != a.ToHolderID || h.OperatorRole != toRole || h.Reason != a.ReviewReason || b.HolderID != a.ToHolderID || a.TransferNo != b.TransferCount {
					return bad
				}
			case "RejectBLTransfer":
				if a.Status != BLTransferRejected || h.OperatorID != a.ToHolderID || h.OperatorRole != toRole || h.Reason != a.ReviewReason || a.TransferNo != b.TransferCount+1 {
					return bad
				}
			case "WithdrawBLTransfer":
				if a.Status != BLTransferWithdrawn || h.OperatorID != a.FromHolderID || h.OperatorRole != fromRole || h.Reason != a.WithdrawReason || a.TransferNo != b.TransferCount+1 {
					return bad
				}
			}
		}
	case "RequestBLSurrender", "ApproveBLSurrender", "RejectBLSurrender", "WithdrawBLSurrender":
		if h.AmendmentID != "" || h.TransferID != "" || validateID(h.SurrenderID) != nil || b.TransferCount != 2 || b.ConfirmationStatus != BLConfirmationAccepted || h.OldHolderID != b.ImporterID {
			return bad
		}
		a, e := loadBLSurrender(b, h.SurrenderID)
		if e != nil {
			return e
		}
		if a.Status != h.NewApplicationStatus || a.UpdatedAt != h.Timestamp || a.BLVersion != v.Version || a.BLVersionHash != v.DataHash {
			return bad
		}
		if h.Action == "RequestBLSurrender" {
			if a.Status != BLSurrenderPending || h.OldApplicationStatus != "" || b.PendingSurrenderID != a.SurrenderID || h.OperatorID != b.ImporterID || h.OperatorRole != RoleImporter || h.Reason != a.ApplyReason {
				return bad
			}
		} else {
			if h.OldApplicationStatus != BLSurrenderPending || blPendingError(b) != nil {
				return bad
			}
			switch h.Action {
			case "ApproveBLSurrender":
				if a.Status != BLSurrenderApproved || h.OperatorID != b.CarrierID || h.OperatorRole != RoleCarrier || h.Reason != a.ReviewReason || b.Status != BLStatusSurrendered || b.SurrenderedAt != h.Timestamp {
					return bad
				}
			case "RejectBLSurrender":
				if a.Status != BLSurrenderRejected || h.OperatorID != b.CarrierID || h.OperatorRole != RoleCarrier || h.Reason != a.ReviewReason {
					return bad
				}
			case "WithdrawBLSurrender":
				if a.Status != BLSurrenderWithdrawn || h.OperatorID != b.ImporterID || h.OperatorRole != RoleImporter || h.Reason != a.WithdrawReason {
					return bad
				}
			}
		}
	default:
		return bad
	}
	return nil
}
