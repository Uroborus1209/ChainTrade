package main

func settlementHash(r SettlementReceipt) (string, error) {
	r.DataHash = ""
	return hashJSON(r)
}

// 校验结算最终性记录
func checkSettlementFinality(r *SettlementReceipt, revision int64) error {
	var f SettlementFinality
	ok, e := readJSONState(KeySettlementFinality, r.OrderID, &f)
	if e != nil {
		return e
	}
	if !ok || f.OrderID != r.OrderID || f.LCID != r.LCID || f.PresentationID != r.PresentationID || f.SettlementID != r.SettlementID || f.SettlementHash != r.DataHash || f.RequestID != r.RequestID || f.TxID != r.TxID || f.ApprovalRevision < 3 || (revision != 0 && f.ApprovalRevision != revision) || !pdfHashPattern.MatchString(f.ApprovalDataHash) {
		return tradeCorrupted()
	}
	var h LCPresentationHistory
	ok, e = readJSONState(KeyLCPresentationHistory, versionField(f.PresentationID, f.ApprovalRevision), &h)
	if e != nil {
		return e
	}
	if !ok || h.PresentationID != f.PresentationID || h.OrderID != f.OrderID || h.ContractVersion != r.ContractVersion || h.Revision != f.ApprovalRevision || h.Action != "ApproveLCPresentation" || h.OldStatus != PresentationStatusPending || h.NewStatus != PresentationStatusApproved || h.NewDataHash != f.ApprovalDataHash || h.SettlementID != f.SettlementID || h.SettlementHash != f.SettlementHash || h.SnapshotHash != r.PresentationHash || h.NewLCVersion != r.LCVersion || h.NewLCBasisHash != r.LCDataHash || h.NewBLVersion != r.BLVersion || h.NewBLBasisHash != r.BLDataHash || h.OperatorID != r.ReviewerID || h.OperatorRole != RoleBank || h.Timestamp != r.SettledAt || h.Reason != r.ReviewReason || h.RequestID != f.RequestID || h.TxID != f.TxID {
		return tradeCorrupted()
	}
	return nil
}

// 查询交单关联的结算记录
func readSettlementForPresentation(o *TradeOrder, a *LCPresentation, s *LCPresentationSnapshot) (*SettlementReceipt, error) {
	if (o.Status != OrderStatusConfirmed && o.Status != OrderStatusCompleted) || a.Status != PresentationStatusApproved || s == nil || validateID(a.SettlementID) != nil {
		return nil, tradeCorrupted()
	}
	var r SettlementReceipt
	ok, e := readJSONState(KeySettlementReceipt, a.SettlementID, &r)
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, tradeCorrupted()
	}
	h, e := settlementHash(r)
	if e != nil {
		return nil, e
	}
	if r.DataHash != h || r.SettlementID != a.SettlementID || r.PresentationID != a.PresentationID || r.PresentationHash != s.DataHash || r.OrderID != o.OrderID || r.ContractVersion != s.ContractVersion || r.ContractDataHash != s.ContractDataHash || r.LCID != s.LCID || r.LCVersion != s.LCVersion || r.LCDataHash != s.LCDataHash || r.BLID != s.BLID || r.BLVersion != s.BLVersion || r.BLDataHash != s.BLDataHash || r.PayerID != o.BankID || r.PayeeID != o.ExporterID || r.ApplicantID != o.ImporterID || r.Amount != s.Amount || r.Amount <= 0 || r.Currency != s.Currency || r.Mode != SettlementModeSimulated || r.Status != SettlementStatusSettled || r.ReviewerID != o.BankID || r.ReviewerID != a.ReviewerID || r.ReviewReason != a.ReviewReason || validateReason(r.ReviewReason, false) != nil || r.ReviewedAt != r.SettledAt || r.SettledAt != a.ReviewedAt || r.SettledAt != a.UpdatedAt || r.SettledAt < s.SubmittedAt || validateID(r.RequestID) != nil || r.TxID == "" {
		return nil, tradeCorrupted()
	}
	for _, k := range [][2]string{{KeySettlementUniqueOrder, o.OrderID}, {KeySettlementUniqueLC, r.LCID}, {KeySettlementUniquePresentation, a.PresentationID}} {
		if e = requireTradeIndexValue(k[0], k[1], r.SettlementID); e != nil {
			return nil, e
		}
	}
	if e = checkSettlementFinality(&r, a.Revision); e != nil {
		return nil, e
	}
	l, e := loadLC(r.LCID)
	if e != nil {
		return nil, blLinkedError(e)
	}
	b, e := loadBL(r.BLID)
	if e != nil {
		return nil, blLinkedError(e)
	}
	if l.Version != r.LCVersion || l.PendingAmendmentID != "" || l.UpdatedAt > s.SubmittedAt || b.Version != r.BLVersion || b.TransferCount < 1 || b.PendingAmendmentID != "" || b.ConfirmationStatus != BLConfirmationAccepted || b.ConfirmedAt > s.SubmittedAt {
		return nil, tradeCorrupted()
	}
	if e = blAbsent(KeyContractPendingPresentation, versionField(o.OrderID, o.Version), ErrStateCorrupted); e != nil {
		return nil, e
	}
	return &r, nil
}

// 加载并校验订单结算上下文
func loadOrderSettlementContext(o *TradeOrder, lcID string) (*SettlementReceipt, error) {
	if o == nil || validateID(lcID) != nil {
		return nil, tradeCorrupted()
	}
	id, ok, e := lcIndex(KeySettlementUniqueOrder, o.OrderID)
	if e != nil {
		return nil, e
	}
	lid, exists, e := lcIndex(KeySettlementUniqueLC, lcID)
	if e != nil {
		return nil, e
	}
	finality, e := stateExists(KeySettlementFinality, o.OrderID)
	if e != nil {
		return nil, e
	}
	if ok != exists || id != lid || ok != finality {
		return nil, tradeCorrupted()
	}
	if !ok {
		ids, scanErr := readTradeIndexRange(KeyOrderPresentationIndex, o.OrderID+":", o.OrderID+";")
		if scanErr != nil {
			return nil, scanErr
		}
		for _, presentationID := range ids {
			var candidate LCPresentation
			found, readErr := readJSONState(KeyLCPresentation, presentationID, &candidate)
			if readErr != nil {
				return nil, readErr
			}
			if !found || candidate.PresentationID != presentationID || candidate.OrderID != o.OrderID {
				return nil, tradeCorrupted()
			}
			if candidate.Status == PresentationStatusApproved || candidate.SettlementID != "" {
				return nil, tradeCorrupted()
			}
		}
		if o.Status == OrderStatusCompleted {
			return nil, tradeCorrupted()
		}
		return nil, nil
	}
	var r SettlementReceipt
	found, e := readJSONState(KeySettlementReceipt, id, &r)
	if e != nil {
		return nil, e
	}
	if !found || r.SettlementID != id || r.OrderID != o.OrderID || r.LCID != lcID || validateID(r.PresentationID) != nil {
		return nil, tradeCorrupted()
	}
	a, e := loadLCPresentation(o, r.PresentationID)
	if e != nil {
		if e.Error() == ErrPresentationNotFound || e.Error() == ErrPermissionDenied {
			return nil, tradeCorrupted()
		}
		return nil, e
	}
	if a.Status != PresentationStatusApproved || a.SettlementID != id {
		return nil, tradeCorrupted()
	}
	return &r, nil
}

// 审计交单提交时的提单历史依据
func auditPresentationBLBasis(o *TradeOrder, b *BillOfLading, l *LetterOfCredit, s *LCPresentationSnapshot) error {
	basis, e := loadLCVersion(b.LCID, b.LCVersion)
	if e != nil {
		return blLinkedError(e)
	}
	if b.TransferCount < 1 || b.Version != s.BLVersion || b.ConfirmationStatus != BLConfirmationAccepted || b.ConfirmedAt > s.SubmittedAt || basis.DataHash != b.LCBasisHash || basis.OrderID != o.OrderID || basis.ContractVersion != s.ContractVersion || basis.ApplicantID != o.ImporterID || basis.BeneficiaryID != o.ExporterID || basis.BankID != o.BankID || basis.CreatedAt > b.IssuedAt || b.IssuedAt >= basis.ExpiryAt {
		return tradeCorrupted()
	}
	d, e := loadDocument(b.DocumentID)
	if e != nil {
		return blLinkedError(e)
	}
	if d.DocumentType != DocumentTypeBillOfLading || d.OrderID != o.OrderID || d.ContractVersion != s.ContractVersion || d.EffectiveVersion != s.BLVersion || d.LatestVersion != s.BLVersion || d.Revision != s.BLVersion || d.PendingVersion != 0 {
		return tradeCorrupted()
	}
	for _, k := range [][3]string{{KeyBLDocumentUnique, b.DocumentID, b.BLID}, {KeyOrderDocumentIndex, o.OrderID + ":" + b.DocumentID, b.DocumentID}, {KeyContractDocumentIndex, versionField(o.OrderID, s.ContractVersion) + ":" + b.DocumentID, b.DocumentID}} {
		if e = requireTradeIndexValue(k[0], k[1], k[2]); e != nil {
			return e
		}
	}
	v, _, e := checkBLDocumentVersion(o, b, d, basis, s.BLVersion)
	if e != nil {
		return blLinkedError(e)
	}
	if v.DataHash != s.BLDataHash {
		return tradeCorrupted()
	}
	return auditBLHistoryMode(o, b, &BLContext{BL: b, LC: l, BasisLC: basis, Effective: v, Document: &DocumentDetailResult{Document: d}}, s.SubmittedAt)
}
