package main

import "errors"

// 校验提单结算所需的历史依据
func settlementForBL(b *BillOfLading, v *BLVersion) (*SettlementReceipt, error) {
	if b == nil || v == nil {
		return nil, tradeCorrupted()
	}
	o, e := loadOrder(b.OrderID)
	if e != nil {
		return nil, blLinkedError(e)
	}
	s, e := loadOrderSettlementContext(o, b.LCID)
	if e != nil {
		return nil, e
	}
	if s == nil {
		return nil, nil
	}
	if s.OrderID != b.OrderID || s.ContractVersion != b.ContractVersion || s.BLID != b.BLID || s.BLVersion != v.Version || s.BLDataHash != v.DataHash || s.PayerID != b.BankID || s.ApplicantID != b.ImporterID || s.PayeeID != b.ExporterID {
		return nil, tradeCorrupted()
	}
	return s, nil
}
func requireSettlementForBLTransfer(b *BillOfLading, v *BLVersion, at int64) (*SettlementReceipt, error) {
	s, e := settlementForBL(b, v)
	if e != nil {
		return nil, e
	}
	if s == nil {
		return nil, errors.New(ErrBLSettlementRequired)
	}
	if s.SettledAt > at {
		return nil, tradeCorrupted()
	}
	return s, nil
}
func validateBLTransferSettlement(b *BillOfLading, v *BLVersion, a *BLTransfer) error {
	if a.TransferNo == 1 {
		if a.SettlementID != "" || a.SettlementHash != "" {
			return tradeCorrupted()
		}
		return nil
	}
	s, e := requireSettlementForBLTransfer(b, v, a.AppliedAt)
	if e != nil {
		if e.Error() == ErrBLSettlementRequired {
			return tradeCorrupted()
		}
		return e
	}
	if a.SettlementID != s.SettlementID || a.SettlementHash != s.DataHash {
		return tradeCorrupted()
	}
	return nil
}
