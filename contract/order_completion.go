package main

import (
	"encoding/json"
	"errors"
)

const KeyOrderCompletion = "order_completion"
const ErrOrderCompletionNotEligible = "ERR_ORDER_COMPLETION_NOT_ELIGIBLE"

type OrderCompletionRecord struct {
	OrderID          string `json:"order_id"`
	ContractVersion  int64  `json:"contract_version"`
	OldOrderRevision int64  `json:"old_order_revision"`
	NewOrderRevision int64  `json:"new_order_revision"`
	SettlementID     string `json:"settlement_id"`
	SettlementHash   string `json:"settlement_hash"`
	DeliveryID       string `json:"delivery_id"`
	DeliveryHash     string `json:"delivery_hash"`
	BLID             string `json:"bl_id"`
	BLVersion        int64  `json:"bl_version"`
	BLRevision       int64  `json:"bl_revision"`
	ShipmentID       string `json:"shipment_id"`
	ShipmentRevision int64  `json:"shipment_revision"`
	CompletedAt      int64  `json:"completed_at"`
	RequestID        string `json:"request_id"`
	TxID             string `json:"tx_id"`
	DataHash         string `json:"data_hash"`
}

func completionHash(r OrderCompletionRecord) (string, error) { r.DataHash = ""; return hashJSON(r) }

// 校验订单完成回执
func checkCompletionReceipt(d *DeliveryReceipt, res *TradeOperationResult) error {
	o, e := loadOrder(d.OrderID)
	if e != nil {
		return blLinkedError(e)
	}
	var c OrderCompletionRecord
	ok, e := readJSONState(KeyOrderCompletion, o.OrderID, &c)
	if e != nil {
		return e
	}
	h, e := completionHash(c)
	if e != nil {
		return e
	}
	if !ok || o.Status != OrderStatusCompleted || !o.LCOpened || !o.BLIssued || o.Version != d.ContractVersion || o.Revision != res.OrderRevision || o.CompletedAt != d.CreatedAt || o.UpdatedAt != d.CreatedAt || c.OrderID != o.OrderID || c.ContractVersion != o.Version || c.OldOrderRevision != o.Revision-1 || c.NewOrderRevision != o.Revision || c.CompletedAt != d.CreatedAt || c.DataHash != h || h != res.CompletionHash || c.DeliveryID != d.DeliveryID || c.DeliveryHash != d.DataHash || c.SettlementID != res.SettlementID || c.BLID != d.BLRef.ID || c.BLVersion != d.BLRef.Version || c.BLRevision != res.BLRevision || c.ShipmentID != d.ShipmentID || c.ShipmentRevision != res.ShipmentRevision || c.RequestID != d.RequestID || c.TxID != d.TxID {
		return tradeCorrupted()
	}
	if e = checkCompletionSettlement(o, d, &c); e != nil {
		return e
	}
	seq, e := loadHistorySequence(o.OrderID)
	if e != nil {
		return e
	}
	if seq != o.Revision || seq > 9999999999 {
		return tradeCorrupted()
	}
	var oh OrderHistory
	ok, e = readJSONState(KeyOrderHistory, historyField(o.OrderID, seq), &oh)
	if e != nil {
		return e
	}
	if !ok || oh.OrderID != o.OrderID || oh.Sequence != seq || oh.Operation != OperationComplete || oh.OperatorID != o.CarrierID || oh.OperatorOrg != OrgCarrier || oh.OldStatus != OrderStatusConfirmed || oh.NewStatus != OrderStatusCompleted || oh.OldVersion != o.Version || oh.NewVersion != o.Version || oh.OldRevision != c.OldOrderRevision || oh.NewRevision != c.NewOrderRevision || oh.RelatedID != d.DeliveryID || oh.RequestID != d.RequestID || oh.TxID != d.TxID || oh.Timestamp != c.CompletedAt || oh.Reason != "" {
		return tradeCorrupted()
	}
	if e = checkCompletionPredecessor(o, c.BLID, c.OldOrderRevision, c.CompletedAt); e != nil {
		return e
	}
	if e = blAbsent(KeyOrderHistory, historyField(o.OrderID, seq+1), ErrStateCorrupted); e != nil {
		return e
	}
	return checkCompletionPendingSlots(o)
}

func checkCompletionSettlement(o *TradeOrder, d *DeliveryReceipt, c *OrderCompletionRecord) error {
	var r SettlementReceipt
	ok, e := readJSONState(KeySettlementReceipt, c.SettlementID, &r)
	if e != nil {
		return e
	}
	h, e := settlementHash(r)
	if e != nil {
		return e
	}
	if !ok || r.SettlementID != c.SettlementID || r.DataHash != h || h != c.SettlementHash || r.OrderID != o.OrderID || r.ContractVersion != o.Version || r.BLID != d.BLRef.ID || r.BLVersion != d.BLRef.Version || r.BLDataHash != d.BLRef.DataHash || r.Status != SettlementStatusSettled || r.Mode != SettlementModeSimulated || r.SettledAt <= 0 || r.SettledAt > d.DeliveryTime || r.PayerID != o.BankID || r.PayeeID != o.ExporterID || r.ApplicantID != o.ImporterID || r.Amount != o.Amount || r.Currency != o.Currency {
		return tradeCorrupted()
	}
	for _, k := range [][2]string{{KeySettlementUniqueOrder, o.OrderID}, {KeySettlementUniqueLC, r.LCID}, {KeySettlementUniquePresentation, r.PresentationID}} {
		if e = requireTradeIndexValue(k[0], k[1], r.SettlementID); e != nil {
			return e
		}
	}
	return checkSettlementFinality(&r, 0)
}

// 校验订单完成前的状态约束
func checkCompletionPredecessor(o *TradeOrder, blID string, revision, at int64) error {
	if revision < 1 || at <= 0 {
		return tradeCorrupted()
	}
	var h OrderHistory
	ok, e := readJSONState(KeyOrderHistory, historyField(o.OrderID, revision), &h)
	if e != nil {
		return e
	}
	if !ok || h.OrderID != o.OrderID || h.Sequence != revision || h.Operation != OperationIssueBL || h.RelatedID != blID || h.OperatorID != o.CarrierID || h.OperatorOrg != OrgCarrier || h.OldStatus != OrderStatusConfirmed || h.NewStatus != OrderStatusConfirmed || h.OldVersion != o.Version || h.NewVersion != o.Version || h.OldRevision != revision-1 || h.NewRevision != revision || h.Timestamp <= 0 || h.Timestamp > at || validateID(h.RequestID) != nil || h.TxID == "" || h.Reason != "" {
		return tradeCorrupted()
	}
	rec, found, e := loadRequestRecord(o.CarrierID, h.RequestID)
	if e != nil {
		return e
	}
	var r BLOperationResult
	if !found || rec.Method != "IssueBL" || rec.OrderID != o.OrderID || rec.CreatedAt != h.Timestamp || rec.TxID != h.TxID || validatePDFHash(rec.PayloadHash) != nil || json.Unmarshal([]byte(rec.Result), &r) != nil || !validBLReplay("IssueBL", &r) || r.OrderID != o.OrderID || r.ContractVersion != o.Version || r.BLID != blID || r.OrderRevision != revision || r.RequestID != h.RequestID || r.TxID != h.TxID {
		return tradeCorrupted()
	}
	return nil
}
func checkCompletionPendingSlots(o *TradeOrder) error {
	for _, k := range [][2]string{{KeyOrderPendingAmendment, o.OrderID}, {KeyOrderPendingCancellation, o.OrderID}, {KeyContractPendingPresentation, versionField(o.OrderID, o.Version)}, {KeyContractPendingLCApplication, versionField(o.OrderID, o.Version)}, {KeyContractPendingBLDraft, versionField(o.OrderID, o.Version)}, {KeyInspectionPending, versionField(o.OrderID, o.Version)}, {KeyOriginPending, versionField(o.OrderID, o.Version)}, {KeyCustomsPending, versionField(o.OrderID, o.Version)}} {
		if e := blAbsent(k[0], k[1], ErrStateCorrupted); e != nil {
			return e
		}
	}
	return nil
}
func auditOrderCompletion(x *TradeFulfillmentContext) error {
	o := x.Order
	var r OrderCompletionRecord
	ok, e := readJSONState(KeyOrderCompletion, o.OrderID, &r)
	if e != nil {
		return e
	}
	if o.Status != OrderStatusCompleted {
		if ok || o.CompletedAt != 0 || x.Delivery != nil {
			return tradeCorrupted()
		}
		return nil
	}
	if !ok || x.Delivery == nil || x.Settlement == nil || x.BL == nil || x.Shipment == nil || x.Inspection == nil || x.OriginEffective == nil || x.CustomsEffective == nil || x.Release == nil || x.InspectionPending != nil || x.OriginPending != nil || x.CustomsPending != nil {
		return tradeCorrupted()
	}
	d, b, s, p := x.Delivery, x.BL.BL, x.Shipment, x.Settlement
	h, e := completionHash(r)
	if e != nil {
		return e
	}
	if r.DataHash != h || r.OrderID != o.OrderID || r.ContractVersion != o.Version || r.NewOrderRevision != o.Revision || r.OldOrderRevision != o.Revision-1 || r.OldOrderRevision < 1 || r.SettlementID != p.SettlementID || r.SettlementHash != p.DataHash || r.DeliveryID != d.DeliveryID || r.DeliveryHash != d.DataHash || r.BLID != b.BLID || r.BLVersion != b.Version || r.BLRevision != b.Revision || r.ShipmentID != s.ShipmentID || r.ShipmentRevision != s.Revision || r.CompletedAt != o.CompletedAt || r.CompletedAt != o.UpdatedAt || r.CompletedAt != d.CreatedAt || r.CompletedAt < p.SettledAt || r.RequestID != d.RequestID || r.TxID != d.TxID {
		return tradeCorrupted()
	}
	seq, e := loadHistorySequence(o.OrderID)
	if e != nil {
		return e
	}
	if seq != o.Revision || seq > 9999999999 {
		return tradeCorrupted()
	}
	_, res, e := readDeliveryReceipt(o.OrderID)
	if e != nil {
		return tradeSpecializedLinkedDelivery(e)
	}
	if res.OrderStatus != o.Status || res.OrderRevision != o.Revision || res.CompletionHash != h || res.SettlementID != p.SettlementID {
		return tradeCorrupted()
	}
	if e = blAbsent(KeyOrderHistory, historyField(o.OrderID, seq+1), ErrStateCorrupted); e != nil {
		return e
	}
	for _, k := range []string{KeyOrderPendingAmendment, KeyOrderPendingCancellation} {
		if e = blAbsent(k, o.OrderID, ErrStateCorrupted); e != nil {
			return e
		}
	}
	x.Completion = &r
	return nil
}
func precheckOrderCompletion(x *TradeFulfillmentContext) error {
	o := x.Order
	if x.Settlement == nil || x.BL == nil || x.BL.BL.TransferCount != 2 || x.InspectionPending != nil || x.OriginPending != nil || x.CustomsPending != nil || x.BL.LC.PendingAmendmentID != "" {
		return errors.New(ErrOrderCompletionNotEligible)
	}
	if e := checkCompletionPendingSlots(o); e != nil {
		return e
	}
	seq, e := loadHistorySequence(o.OrderID)
	if e != nil {
		return e
	}
	if seq != o.Revision || seq >= 9999999999 {
		return tradeCorrupted()
	}
	if e = tradeNext(seq); e != nil {
		return e
	}
	if e = checkCompletionPredecessor(o, x.BL.BL.BLID, seq, o.UpdatedAt); e != nil {
		return e
	}
	if e = blAbsent(KeyOrderHistory, historyField(o.OrderID, seq+1), ErrStateCorrupted); e != nil {
		return e
	}
	return blAbsent(KeyOrderCompletion, o.OrderID, ErrStateCorrupted)
}
func buildOrderCompletion(x *TradeFulfillmentContext, d *DeliveryReceipt) (*OrderCompletionRecord, error) {
	o, b, s, p := x.Order, x.BL.BL, x.Shipment, x.Settlement
	r := &OrderCompletionRecord{OrderID: o.OrderID, ContractVersion: o.Version, OldOrderRevision: o.Revision, NewOrderRevision: o.Revision + 1, SettlementID: p.SettlementID, SettlementHash: p.DataHash, DeliveryID: d.DeliveryID, DeliveryHash: d.DataHash, BLID: b.BLID, BLVersion: b.Version, BLRevision: b.Revision + 1, ShipmentID: s.ShipmentID, ShipmentRevision: s.Revision + 1, CompletedAt: d.CreatedAt, RequestID: d.RequestID, TxID: d.TxID}
	var e error
	r.DataHash, e = completionHash(*r)
	return r, e
}
func applyOrderCompletion(o *TradeOrder, r *OrderCompletionRecord) error {
	o.Status = OrderStatusCompleted
	o.Revision = r.NewOrderRevision
	o.CompletedAt = r.CompletedAt
	o.UpdatedAt = r.CompletedAt
	if e := saveOrder(o); e != nil {
		return e
	}
	if e := appendOrderHistory(&OrderHistory{OrderID: o.OrderID, Operation: OperationComplete, OperatorID: o.CarrierID, OperatorOrg: OrgCarrier, OldStatus: OrderStatusConfirmed, NewStatus: OrderStatusCompleted, OldVersion: o.Version, NewVersion: o.Version, OldRevision: r.OldOrderRevision, NewRevision: r.NewOrderRevision, RelatedID: r.DeliveryID, RequestID: r.RequestID, TxID: r.TxID, Timestamp: r.CompletedAt}); e != nil {
		return e
	}
	return createJSONState(KeyOrderCompletion, o.OrderID, r)
}
