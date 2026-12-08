package main

import (
	"encoding/json"
	"errors"
	"math"
)

// 审计提单完整流转历史
func auditBLHistory(o *TradeOrder, b *BillOfLading, c *BLContext) error {
	return auditBLHistoryMode(o, b, c, 0)
}

// 按指定范围审计提单历史
func auditBLHistoryMode(o *TradeOrder, b *BillOfLading, c *BLContext, cutoff int64) error {
	prefix := cutoff > 0
	bad := errors.New(ErrStateCorrupted)
	if o == nil || b == nil || b.Revision < 1 || b.Revision == math.MaxInt64 {
		return bad
	}
	if prefix && (c == nil || c.Document == nil || c.Document.Document == nil || c.Effective == nil || tradeNext(b.Revision) != nil) {
		return bad
	}
	if c != nil {
		if e := auditBLCreditBasis(c); e != nil {
			return e
		}
	}
	var pendingKind, pendingID, confirmationReason, draftHash string
	var confirmedAt, surrenderedAt, withdrawnAt, issuedAt, draftUpdatedAt, transfers, deliveredAt int64
	seen := make(map[string]bool)
	for n := int64(1); n <= b.Revision; n++ {
		h, e := queryBLHistoryRecordMode(b, n, !prefix)
		if e != nil {
			if prefix {
				return blLinkedError(e)
			}
			return e
		}
		if prefix && h.Timestamp > cutoff {
			return bad
		}
		kind, id, opening := "", "", false
		switch h.Action {
		case "CreateBLDraft", "UpdateBLDraft":
			if h.NewStatus != BLStatusDraft || h.NewVersion != 0 || h.NewHolderID != "" || h.NewConfirmationStatus != "" {
				return bad
			}
			draftHash, draftUpdatedAt = h.NewDataHash, h.Timestamp
		case "WithdrawBLDraft":
			if h.NewStatus != BLStatusWithdrawn || h.NewVersion != 0 || h.NewDataHash != draftHash {
				return bad
			}
			withdrawnAt = h.Timestamp
		case "IssueBL":
			if c == nil || issuedAt != 0 || h.NewVersion != 1 || h.OldDataHash != draftHash || h.Timestamp != b.IssuedAt || h.NewStatus != BLStatusIssued || h.NewConfirmationStatus != BLConfirmationPending || h.NewHolderID != b.ExporterID {
				return bad
			}
			if prefix {
				v, _, e := checkBLDocumentVersion(o, b, c.Document.Document, c.BasisLC, 1)
				if e != nil {
					return blLinkedError(e)
				}
				var dh DocumentHistory
				ok, e := readJSONState(KeyDocumentHistory, versionField(b.DocumentID, 1), &dh)
				if e != nil {
					return e
				}
				if !ok || dh.RequestID != h.RequestID || dh.TxID != h.TxID || v.TxID != h.TxID || v.CreatedAt != h.Timestamp {
					return bad
				}
			}
			issuedAt = h.Timestamp
		case "AcceptBL", "ObjectBL":
			if pendingID != "" || transfers != 0 || h.OldHolderID != b.ExporterID {
				return bad
			}
			confirmationReason, confirmedAt = h.Reason, h.Timestamp
		case "ProposeBLAmendment", "ApproveBLAmendment", "RejectBLAmendment":
			if transfers != 0 || h.OldHolderID != b.ExporterID {
				return bad
			}
			kind, id, opening = "amendment", h.AmendmentID, h.Action == "ProposeBLAmendment"
			a, e := loadBLAmendment(b, id)
			if e != nil {
				return blLinkedError(e)
			}
			if a.BaseVersion != h.OldVersion {
				return bad
			}
			if opening {
				if a.AppliedAt != h.Timestamp || a.ApplyReason != h.Reason || h.NewApplicationStatus != BLAmendmentPending {
					return bad
				}
			} else {
				if a.ReviewedAt != h.Timestamp || a.ReviewReason != h.Reason || a.Status != h.NewApplicationStatus {
					return bad
				}
				if h.Action == "ApproveBLAmendment" {
					if a.Status != BLAmendmentApproved || a.NewVersion != h.NewVersion || c == nil {
						return bad
					}
					v, _, e := checkBLDocumentVersion(o, b, c.Document.Document, c.BasisLC, h.NewVersion)
					if e != nil {
						return blLinkedError(e)
					}
					if v.TxID != h.TxID || v.CreatedAt != h.Timestamp {
						return bad
					}
					var dh DocumentHistory
					ok, e := readJSONState(KeyDocumentHistory, versionField(b.DocumentID, h.NewVersion), &dh)
					if e != nil {
						return e
					}
					if !ok || dh.RequestID != h.RequestID || dh.TxID != h.TxID || dh.Reason != h.Reason {
						return bad
					}
					confirmationReason, confirmedAt = h.Reason, h.Timestamp
				} else if a.Status != BLAmendmentRejected {
					return bad
				}
			}
		case "ProposeBLTransfer", "AcceptBLTransfer", "RejectBLTransfer", "WithdrawBLTransfer":
			if h.OldConfirmationStatus != BLConfirmationAccepted {
				return bad
			}
			kind, id, opening = "transfer", h.TransferID, h.Action == "ProposeBLTransfer"
			a, e := loadBLTransfer(b, id)
			if e != nil {
				return blLinkedError(e)
			}
			if a.BLVersion != h.OldVersion || a.BLVersionHash != h.OldDataHash || a.TransferNo != transfers+1 || a.FromHolderID != h.OldHolderID {
				return bad
			}
			if opening {
				if a.AppliedAt != h.Timestamp || a.ApplyReason != h.Reason || h.NewApplicationStatus != BLTransferPending {
					return bad
				}
			} else {
				if a.UpdatedAt != h.Timestamp || a.Status != h.NewApplicationStatus {
					return bad
				}
				switch h.Action {
				case "AcceptBLTransfer":
					if transfers >= 2 || a.Status != BLTransferAccepted || a.ReviewReason != h.Reason || h.NewHolderID != a.ToHolderID {
						return bad
					}
					transfers++
				case "RejectBLTransfer":
					if a.Status != BLTransferRejected || a.ReviewReason != h.Reason {
						return bad
					}
				case "WithdrawBLTransfer":
					if a.Status != BLTransferWithdrawn || a.WithdrawReason != h.Reason {
						return bad
					}
				}
			}
		case "RequestBLSurrender", "ApproveBLSurrender", "RejectBLSurrender", "WithdrawBLSurrender":
			if transfers != 2 || h.OldConfirmationStatus != BLConfirmationAccepted || h.OldHolderID != b.ImporterID {
				return bad
			}
			kind, id, opening = "surrender", h.SurrenderID, h.Action == "RequestBLSurrender"
			a, e := loadBLSurrender(b, id)
			if e != nil {
				return blLinkedError(e)
			}
			if a.BLVersion != h.OldVersion || a.BLVersionHash != h.OldDataHash {
				return bad
			}
			if opening {
				if a.AppliedAt != h.Timestamp || a.ApplyReason != h.Reason || h.NewApplicationStatus != BLSurrenderPending {
					return bad
				}
			} else {
				if a.UpdatedAt != h.Timestamp || a.Status != h.NewApplicationStatus {
					return bad
				}
				switch h.Action {
				case "ApproveBLSurrender":
					if a.Status != BLSurrenderApproved || a.ReviewReason != h.Reason || h.NewHolderID != "" {
						return bad
					}
					surrenderedAt = h.Timestamp
				case "RejectBLSurrender":
					if a.Status != BLSurrenderRejected || a.ReviewReason != h.Reason {
						return bad
					}
				case "WithdrawBLSurrender":
					if a.Status != BLSurrenderWithdrawn || a.WithdrawReason != h.Reason {
						return bad
					}
				}
			}
		case "DeliverGoods":
			if transfers != 2 || surrenderedAt == 0 || h.OldStatus != BLStatusSurrendered || h.NewStatus != BLStatusDelivered {
				return bad
			}
			r, _, e := readDeliveryReceipt(o.OrderID)
			if e != nil {
				return tradeSpecializedLinkedDelivery(e)
			}
			deliveredAt = r.DeliveryTime
		default:
			return bad
		}
		if kind == "" {
			if pendingID != "" || h.OldApplicationStatus != "" || h.NewApplicationStatus != "" {
				return bad
			}
		} else if opening {
			key := kind + ":" + id
			if pendingID != "" || seen[key] || h.OldApplicationStatus != "" {
				return bad
			}
			seen[key] = true
			pendingKind, pendingID = kind, id
		} else {
			wantStatus := BLTransferPending
			if kind == "amendment" {
				wantStatus = BLAmendmentPending
			} else if kind == "surrender" {
				wantStatus = BLSurrenderPending
			}
			if pendingKind != kind || pendingID != id || h.OldApplicationStatus != wantStatus {
				return bad
			}
			pendingKind, pendingID = "", ""
		}
		if h.OldVersion > 0 && h.Action != "ApproveBLSurrender" && h.Action != "DeliverGoods" && h.NewStatus != BLStatusIssued {
			return bad
		}
		if prefix && transfers == 1 {
			if pendingID != "" || c.Effective == nil || h.NewVersion != c.Effective.Version || h.NewDataHash != c.Effective.DataHash || h.NewHolderID != b.BankID || h.NewConfirmationStatus != BLConfirmationAccepted {
				return bad
			}
			break
		}
	}
	if prefix {
		if transfers != 1 || issuedAt != b.IssuedAt || confirmedAt != b.ConfirmedAt || confirmationReason != b.ConfirmationReason || pendingID != "" || withdrawnAt != 0 {
			return bad
		}
		return auditBLRetainedDraft(b, draftHash, draftUpdatedAt)
	}
	if b.TransferCount != transfers || b.ConfirmedAt != confirmedAt || b.ConfirmationReason != confirmationReason || b.IssuedAt != issuedAt || b.WithdrawnAt != withdrawnAt || b.SurrenderedAt != surrenderedAt || b.DeliveredAt != deliveredAt {
		return bad
	}
	var wantKind, wantID string
	if b.PendingAmendmentID != "" {
		wantKind, wantID = "amendment", b.PendingAmendmentID
	}
	if b.PendingTransferID != "" {
		if wantID != "" {
			return bad
		}
		wantKind, wantID = "transfer", b.PendingTransferID
	}
	if b.PendingSurrenderID != "" {
		if wantID != "" {
			return bad
		}
		wantKind, wantID = "surrender", b.PendingSurrenderID
	}
	if pendingKind != wantKind || pendingID != wantID {
		return bad
	}
	if e := auditBLRetainedDraft(b, draftHash, draftUpdatedAt); e != nil {
		return e
	}
	return blAbsent(KeyBLHistory, versionField(b.BLID, b.Revision+1), ErrStateCorrupted)
}

func auditBLRetainedDraft(b *BillOfLading, draftHash string, draftUpdatedAt int64) error {
	bad := errors.New(ErrStateCorrupted)
	d, e := loadBLDraft(b)
	if e != nil {
		return blLinkedError(e)
	}
	hash, e := blDraftHash(d)
	if e != nil {
		return e
	}
	if hash != draftHash || d.UpdatedAt != draftUpdatedAt {
		return bad
	}
	return nil
}

// 校验提单签发时采用的信用证版本
func auditBLCreditBasis(c *BLContext) error {
	bad := errors.New(ErrStateCorrupted)
	if c == nil || c.BL == nil {
		return bad
	}
	return auditLCAcceptanceAt(c.BL, c.LC, c.BasisLC, c.BL.IssuedAt)
}

// 校验指定时点的信用证接受记录
func auditLCAcceptanceAt(b *BillOfLading, l *LetterOfCredit, v *LCVersion, at int64) error {
	bad := errors.New(ErrStateCorrupted)
	if b == nil || l == nil || v == nil || l.Revision < 2 || l.Revision == math.MaxInt64 || v.Version > l.Version || v.LCID != l.LCID || l.LCID != b.LCID || v.OrderID != b.OrderID || v.ContractVersion != b.ContractVersion {
		return bad
	}
	for n := int64(2); n <= l.Revision; n++ {
		var h LCHistory
		ok, e := readJSONState(KeyLCHistory, versionField(l.LCID, n), &h)
		if e != nil {
			return e
		}
		if !ok || h.LCID != l.LCID || h.OrderID != b.OrderID || h.ApplicationID != l.ApplicationID || h.Revision != n {
			return bad
		}
		if h.NewVersion > v.Version {
			break
		}
		if h.NewVersion != v.Version {
			continue
		}
		if (v.Version == 1 && h.Action != "AcceptLC") || (v.Version > 1 && h.Action != "AcceptLCAmendment") {
			continue
		}
		if h.Timestamp < v.CreatedAt || h.Timestamp > at || h.OperatorID != b.ExporterID || h.OperatorRole != RoleExporter || h.NewDataHash != v.DataHash || !validLCHistoryAction(&h) || validateID(h.RequestID) != nil || h.TxID == "" {
			return bad
		}
		if v.Version == 1 && (h.OldVersion != 1 || h.OldDataHash != v.DataHash) {
			return bad
		}
		if v.Version > 1 && (h.AmendmentID != v.AmendmentID || h.TxID != v.TxID || h.Timestamp != v.CreatedAt) {
			return bad
		}
		rec, exists, e := loadRequestRecord(h.OperatorID, h.RequestID)
		if e != nil {
			return e
		}
		var r LCOperationResult
		if !exists || rec.Method != h.Action || rec.OrderID != b.OrderID || rec.TxID != h.TxID || rec.CreatedAt != h.Timestamp || validatePDFHash(rec.PayloadHash) != nil || json.Unmarshal([]byte(rec.Result), &r) != nil || !validLCReplay(h.Action, &r) || r.OrderID != b.OrderID || r.ContractVersion != b.ContractVersion || r.LCID != l.LCID || r.ApplicationID != l.ApplicationID || r.LCVersion != v.Version || r.LCRevision != n || r.RequestID != h.RequestID || r.TxID != h.TxID || r.AmendmentID != h.AmendmentID || r.BeneficiaryStatus != LCBeneficiaryStatusAccepted {
			return bad
		}
		return nil
	}
	return bad
}
