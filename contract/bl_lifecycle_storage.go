package main

import (
	"errors"
	"reflect"
)

func validBLFormalMaster(b *BillOfLading, o *TradeOrder) bool {
	if b == nil || o == nil {
		return false
	}
	if !o.BLIssued || !o.LCOpened || b.OrderID != o.OrderID || b.ContractVersion != o.Version || b.ExporterID != o.ExporterID || b.ImporterID != o.ImporterID || b.CarrierID != o.CarrierID || b.BankID != o.BankID || b.Version < 1 || b.Revision <= b.Version || b.WithdrawnAt != 0 || b.IssuedAt < b.CreatedAt || b.UpdatedAt < b.IssuedAt || validateID(b.LCID) != nil || b.LCVersion < 1 || validatePDFHash(b.LCBasisHash) != nil || validateID(b.DocumentID) != nil {
		return false
	}
	n := 0
	for _, id := range []string{b.PendingAmendmentID, b.PendingTransferID, b.PendingSurrenderID} {
		if id != "" {
			if validateID(id) != nil {
				return false
			}
			n++
		}
	}
	if n > 1 {
		return false
	}
	switch b.ConfirmationStatus {
	case BLConfirmationPending:
		if b.ConfirmedAt != 0 || b.ConfirmationReason != "" {
			return false
		}
	case BLConfirmationAccepted, BLConfirmationObjected:
		if b.ConfirmedAt < b.IssuedAt || b.ConfirmedAt > b.UpdatedAt || validateReason(b.ConfirmationReason, b.ConfirmationStatus == BLConfirmationObjected) != nil {
			return false
		}
	default:
		return false
	}
	if b.Version > 1 && b.ConfirmationStatus != BLConfirmationAccepted {
		return false
	}
	if b.TransferCount < 0 || b.TransferCount > 2 || (b.TransferCount > 0 && b.ConfirmationStatus != BLConfirmationAccepted) || (b.PendingAmendmentID != "" && b.TransferCount != 0) || (b.PendingTransferID != "" && (b.TransferCount >= 2 || b.ConfirmationStatus != BLConfirmationAccepted)) || (b.PendingSurrenderID != "" && (b.TransferCount != 2 || b.ConfirmationStatus != BLConfirmationAccepted)) {
		return false
	}
	switch b.Status {
	case BLStatusIssued:
		return b.HolderID == []string{b.ExporterID, b.BankID, b.ImporterID}[b.TransferCount] && b.SurrenderedAt == 0 && b.DeliveredAt == 0
	case BLStatusSurrendered:
		return b.TransferCount == 2 && b.HolderID == "" && n == 0 && b.SurrenderedAt >= b.IssuedAt && b.SurrenderedAt <= b.UpdatedAt && b.DeliveredAt == 0
	case BLStatusDelivered:
		return b.TransferCount == 2 && b.HolderID == "" && n == 0 && b.SurrenderedAt >= b.IssuedAt && b.DeliveredAt >= b.SurrenderedAt && b.DeliveredAt <= b.UpdatedAt
	}
	return false
}

func loadBLVersion(b *BillOfLading, n int64) (*BLVersion, error) {
	var v BLVersion
	ok, e := readJSONState(KeyBLVersion, versionField(b.BLID, n), &v)
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, errors.New(ErrStateCorrupted)
	}
	h, e := blVersionHash(v)
	if e != nil {
		return nil, e
	}
	if v.BLID != b.BLID || v.OrderID != b.OrderID || v.ContractVersion != b.ContractVersion || v.Version != n || v.DocumentVersion != n || n < 1 || n > b.Version || v.ExporterID != b.ExporterID || v.ImporterID != b.ImporterID || v.CarrierID != b.CarrierID || v.BankID != b.BankID || v.LCID != b.LCID || v.LCVersion != b.LCVersion || v.LCBasisHash != b.LCBasisHash || v.DocumentID != b.DocumentID || v.DataHash != h || v.IssuedAt != b.IssuedAt || v.CreatedAt < b.IssuedAt || v.CreatedAt > b.UpdatedAt || v.TxID == "" {
		return nil, errors.New(ErrStateCorrupted)
	}
	if n == 1 {
		if v.AmendmentID != "" || v.Operation != OperationIssueBL || v.OperatorID != b.CarrierID || v.CreatedAt != b.IssuedAt {
			return nil, errors.New(ErrStateCorrupted)
		}
	} else if validateID(v.AmendmentID) != nil || v.Operation != "ApproveBLAmendment" || v.OperatorID != b.ExporterID {
		return nil, errors.New(ErrStateCorrupted)
	}
	return &v, nil
}
func blPendingError(b *BillOfLading) error {
	if b.PendingAmendmentID != "" {
		return errors.New(ErrPendingBLAmendment)
	}
	if b.PendingTransferID != "" {
		return errors.New(ErrPendingBLTransfer)
	}
	if b.PendingSurrenderID != "" {
		return errors.New(ErrPendingBLSurrender)
	}
	return nil
}
func blReadApplication(k, idx, id, blid, missing string, dst interface{}) error {
	ok, e := readJSONState(k, id, dst)
	if e != nil {
		return e
	}
	if !ok {
		return errors.New(missing)
	}
	return blRequireIndex(idx, blid+":"+id, id)
}
func blNewApplication(k, idx, id, blid, exists string) error {
	if validateID(id) != nil {
		return errors.New(ErrInvalidArgument)
	}
	if e := blAbsent(k, id, exists); e != nil {
		return e
	}
	return blAbsent(idx, blid+":"+id, ErrStateCorrupted)
}
func blSaveApplication(k, idx, id, blid string, v interface{}, create bool) error {
	if !create {
		return writeJSONState(k, id, v)
	}
	if e := createJSONState(k, id, v); e != nil {
		return e
	}
	return createJSONState(idx, blid+":"+id, id)
}
func loadBLAmendment(b *BillOfLading, id string) (*BLAmendment, error) {
	var a BLAmendment
	if e := blReadApplication(KeyBLAmendment, KeyBLAmendmentIndex, id, b.BLID, ErrBLAmendmentNotFound, &a); e != nil {
		return nil, e
	}
	if a.AmendmentID != id || a.BLID != b.BLID || a.OrderID != b.OrderID || a.ApplicantID != b.CarrierID || a.BaseVersion < 1 || a.BaseVersion > b.Version || a.AppliedAt < b.IssuedAt || a.UpdatedAt < a.AppliedAt || a.UpdatedAt > b.UpdatedAt || validateReason(a.ApplyReason, true) != nil {
		return nil, errors.New(ErrStateCorrupted)
	}
	base, e := loadBLVersion(b, a.BaseVersion)
	if e != nil {
		return nil, e
	}
	o, e := loadOrder(b.OrderID)
	if e != nil {
		return nil, e
	}
	lc, e := loadLCVersion(b.LCID, b.LCVersion)
	if e != nil {
		return nil, e
	}
	if a.AppliedAt < base.CreatedAt || !validBLStoredData(a.ProposedData, a.ProposedFile, o, b.IssuedAt) || a.ProposedData.OnBoardDate > lc.LatestShipmentAt || a.ProposedFile.FileHash == base.FileHash {
		return nil, errors.New(ErrStateCorrupted)
	}
	switch a.Status {
	case BLAmendmentPending:
		if b.PendingAmendmentID == id && b.TransferCount == 0 && a.BaseVersion == b.Version && a.Revision == 1 && a.NewVersion == 0 && a.ReviewerID == "" && a.ReviewReason == "" && a.ReviewedAt == 0 && a.UpdatedAt == a.AppliedAt {
			return &a, nil
		}
	case BLAmendmentApproved, BLAmendmentRejected:
		if b.PendingAmendmentID != id && a.Revision == 2 && a.ReviewerID == b.ExporterID && a.ReviewedAt == a.UpdatedAt && validateReason(a.ReviewReason, a.Status == BLAmendmentRejected) == nil && ((a.Status == BLAmendmentApproved && a.NewVersion == a.BaseVersion+1 && a.NewVersion <= b.Version) || (a.Status == BLAmendmentRejected && a.NewVersion == 0)) {
			if a.Status == BLAmendmentApproved {
				next, e := loadBLVersion(b, a.NewVersion)
				if e != nil {
					return nil, e
				}
				if next.AmendmentID != id || next.CreatedAt != a.ReviewedAt || !reflect.DeepEqual(next.BLBusinessData, a.ProposedData) || next.DocumentFile != a.ProposedFile {
					return nil, errors.New(ErrStateCorrupted)
				}
			}
			return &a, nil
		}
	}
	return nil, errors.New(ErrStateCorrupted)
}
func validBLApplicationOutcome(status string, rev, applied, updated, reviewed, withdrawn int64, reviewer, expected, reason, withdrawReason string) bool {
	if updated < applied {
		return false
	}
	switch status {
	case "PENDING":
		return rev == 1 && updated == applied && reviewed == 0 && withdrawn == 0 && reviewer == "" && reason == "" && withdrawReason == ""
	case "ACCEPTED", "APPROVED", "REJECTED":
		return rev == 2 && reviewed == updated && reviewer == expected && validateReason(reason, status == "REJECTED") == nil && withdrawn == 0 && withdrawReason == ""
	case "WITHDRAWN":
		return rev == 2 && withdrawn == updated && reviewed == 0 && reviewer == "" && reason == "" && validateReason(withdrawReason, true) == nil
	}
	return false
}
func loadBLTransferRecord(b *BillOfLading, id string) (*BLTransfer, error) {
	var a BLTransfer
	if e := blReadApplication(KeyBLTransfer, KeyBLTransferIndex, id, b.BLID, ErrBLTransferNotFound, &a); e != nil {
		return nil, e
	}
	if a.TransferID != id || a.BLID != b.BLID || a.OrderID != b.OrderID || a.BLVersion < 1 || a.BLVersion > b.Version || validatePDFHash(a.BLVersionHash) != nil || a.AppliedAt < b.IssuedAt || a.UpdatedAt > b.UpdatedAt || validateReason(a.ApplyReason, false) != nil || a.Status == "APPROVED" || !validBLApplicationOutcome(a.Status, a.Revision, a.AppliedAt, a.UpdatedAt, a.ReviewedAt, a.WithdrawnAt, a.ReviewerID, a.ToHolderID, a.ReviewReason, a.WithdrawReason) {
		return nil, errors.New(ErrStateCorrupted)
	}
	if !((a.TransferNo == 1 && a.TransferType == BLTransferExporterToBank && a.FromHolderID == b.ExporterID && a.ToHolderID == b.BankID) || (a.TransferNo == 2 && a.TransferType == BLTransferBankToImporter && a.FromHolderID == b.BankID && a.ToHolderID == b.ImporterID)) {
		return nil, errors.New(ErrStateCorrupted)
	}
	v, e := loadBLVersion(b, a.BLVersion)
	if e != nil {
		return nil, e
	}
	if a.BLVersionHash != v.DataHash || a.AppliedAt < v.CreatedAt {
		return nil, errors.New(ErrStateCorrupted)
	}
	switch a.Status {
	case BLTransferPending:
		if b.PendingTransferID != id || b.Status != BLStatusIssued || a.BLVersion != b.Version || a.TransferNo != b.TransferCount+1 || a.FromHolderID != b.HolderID {
			return nil, errors.New(ErrStateCorrupted)
		}
	case BLTransferAccepted:
		if b.PendingTransferID == id || a.BLVersion != b.Version || a.TransferNo > b.TransferCount {
			return nil, errors.New(ErrStateCorrupted)
		}
	default:
		if b.PendingTransferID == id {
			return nil, errors.New(ErrStateCorrupted)
		}
	}
	return &a, nil
}
func loadBLSurrender(b *BillOfLading, id string) (*BLSurrender, error) {
	var a BLSurrender
	if e := blReadApplication(KeyBLSurrender, KeyBLSurrenderIndex, id, b.BLID, ErrBLSurrenderNotFound, &a); e != nil {
		return nil, e
	}
	if a.SurrenderID != id || a.BLID != b.BLID || a.OrderID != b.OrderID || a.HolderID != b.ImporterID || a.CarrierID != b.CarrierID || a.BLVersion < 1 || a.BLVersion > b.Version || validatePDFHash(a.BLVersionHash) != nil || a.AppliedAt < b.IssuedAt || a.UpdatedAt > b.UpdatedAt || validateReason(a.ApplyReason, false) != nil || a.Status == "ACCEPTED" || !validBLApplicationOutcome(a.Status, a.Revision, a.AppliedAt, a.UpdatedAt, a.ReviewedAt, a.WithdrawnAt, a.ReviewerID, a.CarrierID, a.ReviewReason, a.WithdrawReason) {
		return nil, errors.New(ErrStateCorrupted)
	}
	v, e := loadBLVersion(b, a.BLVersion)
	if e != nil {
		return nil, e
	}
	if a.BLVersionHash != v.DataHash || a.AppliedAt < v.CreatedAt || a.BLVersion != b.Version || b.TransferCount != 2 {
		return nil, errors.New(ErrStateCorrupted)
	}
	switch a.Status {
	case BLSurrenderPending:
		if b.PendingSurrenderID != id || b.Status != BLStatusIssued {
			return nil, errors.New(ErrStateCorrupted)
		}
	case BLSurrenderApproved:
		if b.PendingSurrenderID == id || (b.Status != BLStatusSurrendered && b.Status != BLStatusDelivered) || b.SurrenderedAt != a.ReviewedAt {
			return nil, errors.New(ErrStateCorrupted)
		}
	default:
		if b.PendingSurrenderID == id {
			return nil, errors.New(ErrStateCorrupted)
		}
	}
	return &a, nil
}

func loadBLTransfer(b *BillOfLading, id string) (*BLTransfer, error) {
	a, e := loadBLTransferRecord(b, id)
	if e != nil {
		return nil, e
	}
	if a.TransferNo == 1 {
		if e = validateBLTransferSettlement(b, nil, a); e != nil {
			return nil, e
		}
		return a, nil
	}
	v, e := loadBLVersion(b, a.BLVersion)
	if e != nil {
		return nil, e
	}
	if e = validateBLTransferSettlement(b, v, a); e != nil {
		return nil, e
	}
	return a, nil
}
