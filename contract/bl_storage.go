package main

import (
	"errors"
	"reflect"
)

func loadBL(id string) (*BillOfLading, error) {
	var b BillOfLading
	ok, e := readJSONState(KeyBL, id, &b)
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, errors.New(ErrBLNotFound)
	}
	if validateID(id) != nil || b.BLID != id || validateID(b.ExporterID) != nil || validateID(b.ImporterID) != nil || validateID(b.CarrierID) != nil || validateID(b.BankID) != nil || validateID(b.OrderID) != nil || b.ContractVersion < 1 || b.Revision < 1 || b.CreatedAt <= 0 || b.UpdatedAt < b.CreatedAt {
		return nil, errors.New(ErrStateCorrupted)
	}
	return &b, nil
}
func loadBLDraft(b *BillOfLading) (*BLDraftData, error) {
	var d BLDraftData
	ok, e := readJSONState(KeyBLDraft, b.BLID, &d)
	if e != nil {
		return nil, e
	}
	if !ok || d.BLID != b.BLID || d.OrderID != b.OrderID || d.ContractVersion != b.ContractVersion || d.CreatedAt != b.CreatedAt || d.UpdatedAt < d.CreatedAt || d.UpdatedAt > b.UpdatedAt {
		return nil, errors.New(ErrStateCorrupted)
	}
	return &d, nil
}
func blRequireIndex(k, f, id string) error {
	v, ok, e := lcIndex(k, f)
	if e != nil {
		return e
	}
	if !ok || v != id {
		return errors.New(ErrStateCorrupted)
	}
	return nil
}
func blAbsent(k, f, code string) error {
	ok, e := stateExists(k, f)
	if e != nil {
		return e
	}
	if ok {
		return errors.New(code)
	}
	return nil
}

// 校验提单签发前的主记录状态
func validBLDraftMaster(b *BillOfLading, o *TradeOrder) bool {
	return b.OrderID == o.OrderID && b.ContractVersion == o.Version && b.ExporterID == o.ExporterID && b.ImporterID == o.ImporterID && b.CarrierID == o.CarrierID && b.BankID == o.BankID && b.Status == BLStatusDraft && b.Version == 0 && b.HolderID == "" && b.LCID == "" && b.LCVersion == 0 && b.LCBasisHash == "" && b.DocumentID == "" && b.ConfirmationStatus == "" && b.ConfirmationReason == "" && b.ConfirmedAt == 0 && b.TransferCount == 0 && b.PendingAmendmentID == "" && b.PendingTransferID == "" && b.PendingSurrenderID == "" && b.WithdrawnAt == 0 && b.IssuedAt == 0 && b.SurrenderedAt == 0 && b.DeliveredAt == 0
}

func validBLStoredData(data BLBusinessData, file DocumentFile, o *TradeOrder, at int64) bool {
	tt := data.BLTransportInput
	tt.ContainerNumbers = append([]string(nil), tt.ContainerNumbers...)
	tt.SealNumbers = append([]string(nil), tt.SealNumbers...)
	f := file
	return normalizeBLTransport(&tt, o, at) == nil && reflect.DeepEqual(tt, data.BLTransportInput) && normalizeBLFile(&f) == nil && f == file && data.GoodsName == o.GoodsName && data.GoodsDesc == o.GoodsDesc && data.Quantity == o.Quantity && data.QuantityUnit == o.QuantityUnit
}

// 读取并校验提单草稿数据
func checkedBLDraft(b *BillOfLading, o *TradeOrder) (*BLDraftData, error) {
	bad := errors.New(ErrStateCorrupted)
	d, e := loadBLDraft(b)
	if e != nil {
		return nil, e
	}
	if d.UpdatedAt != b.UpdatedAt || !validBLStoredData(d.BLBusinessData, d.DocumentFile, o, d.UpdatedAt) {
		return nil, bad
	}
	hash, e := blDraftHash(d)
	if e != nil {
		return nil, e
	}
	var h BLHistory
	ok, e := readJSONState(KeyBLHistory, versionField(b.BLID, b.Revision), &h)
	if e != nil {
		return nil, e
	}
	if !ok || h.BLID != b.BLID || h.OrderID != b.OrderID || h.Revision != b.Revision || h.Timestamp != b.UpdatedAt || h.NewStatus != BLStatusDraft || h.NewVersion != 0 || h.NewDataHash != hash || h.OperatorID != b.CarrierID || h.OperatorRole != RoleCarrier || validateID(h.RequestID) != nil || h.TxID == "" || h.Reason != "" || h.OldVersion != 0 || h.NewHolderID != "" || h.OldHolderID != "" || h.NewConfirmationStatus != "" || h.OldConfirmationStatus != "" || h.AmendmentID != "" || h.TransferID != "" || h.SurrenderID != "" || h.OldApplicationStatus != "" || h.NewApplicationStatus != "" {
		return nil, bad
	}
	if b.Revision == 1 {
		if h.Action != "CreateBLDraft" || h.OldStatus != "" || h.OldDataHash != "" {
			return nil, bad
		}
	} else if h.Action != "UpdateBLDraft" || h.OldStatus != BLStatusDraft || validatePDFHash(h.OldDataHash) != nil || h.OldDataHash == hash {
		return nil, bad
	}
	return d, nil
}
