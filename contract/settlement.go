package main

// 校验交单批准及结算条件
func requireSettlementEligibility(o *TradeOrder, a *LCPresentation, s *LCPresentationSnapshot, b *BLContext, now int64) error {
	if a.Status != PresentationStatusPending || s == nil || a.SnapshotHash != s.DataHash {
		return presentationErr(ErrInvalidPresentationStatus)
	}
	if now < s.SubmittedAt || now < a.UpdatedAt || now < b.LC.UpdatedAt || now < b.BL.UpdatedAt {
		return presentationErr(ErrInvalidPresentationTime)
	}
	deadline, e := validatePresentationEligibilityAt(o, a, b, now, s.SubmittedAt)
	if e != nil {
		return e
	}
	if deadline != s.DeadlineAt {
		return tradeCorrupted()
	}
	return nil
}
func buildSettlementReceipt(s *LCPresentationSnapshot, id, reason string, caller *Identity, ctx *IdempotencyContext, tx *TransactionInfo) (*SettlementReceipt, error) {
	r := &SettlementReceipt{SettlementID: id, PresentationID: s.PresentationID, PresentationHash: s.DataHash, OrderID: s.OrderID, ContractVersion: s.ContractVersion, ContractDataHash: s.ContractDataHash, LCID: s.LCID, LCVersion: s.LCVersion, LCDataHash: s.LCDataHash, BLID: s.BLID, BLVersion: s.BLVersion, BLDataHash: s.BLDataHash, PayerID: s.BankID, PayeeID: s.ApplicantID, ApplicantID: s.ImporterID, Amount: s.Amount, Currency: s.Currency, Mode: SettlementModeSimulated, Status: SettlementStatusSettled, ReviewerID: caller.IdentityID, ReviewReason: reason, ReviewedAt: tx.Timestamp, SettledAt: tx.Timestamp, RequestID: ctx.RequestID, TxID: tx.TxID}
	var e error
	r.DataHash, e = settlementHash(*r)
	return r, e
}
func precheckSettlementSlots(o *TradeOrder, a *LCPresentation, id string) error {
	if e := blAbsent(KeySettlementReceipt, id, ErrSettlementAlreadyExists); e != nil {
		return e
	}
	for _, k := range [][2]string{{KeySettlementUniqueOrder, o.OrderID}, {KeySettlementUniqueLC, a.LCID}, {KeySettlementUniquePresentation, a.PresentationID}} {
		if e := blAbsent(k[0], k[1], ErrStateCorrupted); e != nil {
			return e
		}
	}
	return blAbsent(KeySettlementFinality, o.OrderID, ErrStateCorrupted)
}
func writeSettlementReceipt(r *SettlementReceipt, h *LCPresentationHistory) error {
	if e := createJSONState(KeySettlementReceipt, r.SettlementID, r); e != nil {
		return e
	}
	for _, k := range [][2]string{{KeySettlementUniqueOrder, r.OrderID}, {KeySettlementUniqueLC, r.LCID}, {KeySettlementUniquePresentation, r.PresentationID}} {
		if e := createJSONState(k[0], k[1], r.SettlementID); e != nil {
			return e
		}
	}
	f := SettlementFinality{OrderID: r.OrderID, LCID: r.LCID, PresentationID: r.PresentationID, SettlementID: r.SettlementID, SettlementHash: r.DataHash, ApprovalRevision: h.Revision, ApprovalDataHash: h.NewDataHash, RequestID: r.RequestID, TxID: r.TxID}
	return createJSONState(KeySettlementFinality, r.OrderID, &f)
}
