package main

import (
	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
	"encoding/json"
	"errors"
)

const (
	KeyDeliveryReceipt       = "delivery_receipt"
	KeyDeliveryUniqueOrder   = "delivery_unique_order"
	ErrDeliveryNotFound      = "ERR_DELIVERY_NOT_FOUND"
	ErrDeliveryNotEligible   = "ERR_DELIVERY_NOT_ELIGIBLE"
	ErrDeliveryAlreadyExists = "ERR_DELIVERY_ALREADY_EXISTS"
	ErrInvalidDeliveryTime   = "ERR_INVALID_DELIVERY_TIME"
)

type DeliverGoodsRequest struct {
	TradeRequestBase
	DeliveryID               string `json:"delivery_id"`
	EventID                  string `json:"event_id"`
	ShipmentID               string `json:"shipment_id"`
	BLID                     string `json:"bl_id"`
	ReleaseID                string `json:"release_id"`
	ExpectedShipmentRevision int64  `json:"expected_shipment_revision"`
	ExpectedBLRevision       int64  `json:"expected_bl_revision"`
	ExpectedOrderRevision    int64  `json:"expected_order_revision"`
	DeliveryTime             int64  `json:"delivery_time"`
	DeliveryPlace            string `json:"delivery_place"`
	Remarks                  string `json:"remarks"`
	DocumentFile
}
type DeliveryReceipt struct {
	DeliveryID      string          `json:"delivery_id"`
	OrderID         string          `json:"order_id"`
	ContractVersion int64           `json:"contract_version"`
	ShipmentID      string          `json:"shipment_id"`
	BLRef           TradeVersionRef `json:"bl_ref"`
	ReleaseID       string          `json:"release_id"`
	ReleaseDataHash string          `json:"release_data_hash"`
	SurrenderID     string          `json:"surrender_id"`
	CarrierID       string          `json:"carrier_id"`
	RecipientID     string          `json:"recipient_id"`
	Quantity        int64           `json:"quantity"`
	QuantityUnit    string          `json:"quantity_unit"`
	DeliveryTime    int64           `json:"delivery_time"`
	DeliveryPlace   string          `json:"delivery_place"`
	Remarks         string          `json:"remarks"`
	DocumentFile
	DataHash  string `json:"data_hash"`
	RequestID string `json:"request_id"`
	TxID      string `json:"tx_id"`
	CreatedAt int64  `json:"created_at"`
}

func deliveryHash(r DeliveryReceipt) (string, error) { r.DataHash = ""; return hashJSON(r) }
func validDeliveryReplay(r *TradeOperationResult) bool {
	return r != nil && r.OrderStatus == OrderStatusCompleted && r.OrderRevision > 1 && validatePDFHash(r.CompletionHash) == nil && validateID(r.SettlementID) == nil && r.EntityType == "DELIVERY" && r.EntityID == r.DeliveryID && validateID(r.DeliveryID) == nil && validateID(r.ShipmentID) == nil && validateID(r.BLID) == nil && validateID(r.ReleaseID) == nil && validateID(r.EventID) == nil && r.ContractVersion > 0 && r.Status == ShipmentDelivered && r.ShipmentStatus == ShipmentDelivered && r.BLStatus == BLStatusDelivered && r.Revision == r.ShipmentRevision && r.Revision >= 4 && r.BLRevision > 1 && r.Version > 0 && validatePDFHash(r.EntityDataHash) == nil && validatePDFHash(r.EventDataHash) == nil && r.ApplicationID == "" && r.ApplicationStatus == "" && r.ApplicationRevision == 0 && r.ApplicationDataHash == "" && r.ReportID == "" && r.ReportDataHash == "" && r.DocumentID == ""
}

// 查询交付回执及操作结果
func readDeliveryReceipt(orderID string) (*DeliveryReceipt, *TradeOperationResult, error) {
	id, ok, e := tradeIndex(KeyDeliveryUniqueOrder, orderID)
	if e != nil {
		return nil, nil, e
	}
	if !ok {
		return nil, nil, errors.New(ErrDeliveryNotFound)
	}
	var r DeliveryReceipt
	ok, e = readJSONState(KeyDeliveryReceipt, id, &r)
	if e != nil {
		return nil, nil, e
	}
	f := r.DocumentFile
	h, e := deliveryHash(r)
	if e != nil {
		return nil, nil, e
	}
	if !ok || r.DeliveryID != id || r.OrderID != orderID || r.ContractVersion < 1 || r.DataHash != h || validateID(r.ShipmentID) != nil || validateID(r.BLRef.ID) != nil || r.BLRef.Version < 1 || validatePDFHash(r.BLRef.DataHash) != nil || validateID(r.ReleaseID) != nil || validatePDFHash(r.ReleaseDataHash) != nil || validateID(r.SurrenderID) != nil || validateID(r.CarrierID) != nil || validateID(r.RecipientID) != nil || r.Quantity <= 0 || r.DeliveryTime <= 0 || r.DeliveryTime > r.CreatedAt || validateText(r.DeliveryPlace, MaxTextLength, true) != nil || validateText(r.Remarks, MaxDescriptionLength, false) != nil || normalizeTradePDF(&f, "delivery_receipts") != nil || f != r.DocumentFile || validateID(r.RequestID) != nil || r.TxID == "" {
		return nil, nil, tradeCorrupted()
	}
	rec, ok, e := loadRequestRecord(r.CarrierID, r.RequestID)
	if e != nil {
		return nil, nil, e
	}
	var res TradeOperationResult
	if !ok || rec.Method != "DeliverGoods" || rec.OrderID != orderID || rec.CreatedAt != r.CreatedAt || rec.TxID != r.TxID || validatePDFHash(rec.PayloadHash) != nil || json.Unmarshal([]byte(rec.Result), &res) != nil || !validDeliveryReplay(&res) || res.OrderID != orderID || res.ContractVersion != r.ContractVersion || res.RequestID != r.RequestID || res.TxID != r.TxID || res.DeliveryID != id || res.EntityDataHash != h || res.ShipmentID != r.ShipmentID || res.BLID != r.BLRef.ID || res.Version != r.BLRef.Version || res.ReleaseID != r.ReleaseID {
		return nil, nil, tradeCorrupted()
	}
	if e = checkCompletionReceipt(&r, &res); e != nil {
		return nil, nil, e
	}
	return &r, &res, nil
}
func checkBLDeliveryHistory(b *BillOfLading, v *BLVersion, h *BLHistory) error {
	if b == nil || v == nil || h == nil || h.Revision < 2 {
		return tradeCorrupted()
	}
	r, res, e := readDeliveryReceipt(b.OrderID)
	if e != nil {
		return tradeSpecializedLinkedDelivery(e)
	}
	if h.Action != "DeliverGoods" || h.BLID != b.BLID || h.OrderID != b.OrderID || h.OldStatus != BLStatusSurrendered || h.NewStatus != BLStatusDelivered || h.OldVersion != v.Version || h.NewVersion != v.Version || h.OldDataHash != v.DataHash || h.NewDataHash != v.DataHash || h.OldConfirmationStatus != BLConfirmationAccepted || h.NewConfirmationStatus != BLConfirmationAccepted || h.OldHolderID != "" || h.NewHolderID != "" || h.OperatorID != b.CarrierID || h.OperatorRole != RoleCarrier || h.AmendmentID != "" || h.TransferID != "" || h.SurrenderID != "" || h.OldApplicationStatus != "" || h.NewApplicationStatus != "" || h.Reason != "" || h.RequestID != r.RequestID || h.TxID != r.TxID || h.Timestamp != r.CreatedAt || h.Revision != res.BLRevision || r.BLRef != tradeBLRef(v) || r.CarrierID != b.CarrierID || r.RecipientID != b.ImporterID || r.ContractVersion != b.ContractVersion || b.Status != BLStatusDelivered || b.DeliveredAt != r.DeliveryTime || b.UpdatedAt != r.CreatedAt || b.Revision != h.Revision {
		return tradeCorrupted()
	}
	prev, e := queryBLHistoryRecord(b, h.Revision-1)
	if e != nil {
		return e
	}
	if prev.Action != "ApproveBLSurrender" || prev.NewStatus != BLStatusSurrendered || prev.SurrenderID != r.SurrenderID || prev.Timestamp != b.SurrenderedAt || prev.Timestamp > r.DeliveryTime || prev.NewVersion != v.Version || prev.NewDataHash != v.DataHash {
		return tradeCorrupted()
	}
	a, e := loadBLSurrender(b, r.SurrenderID)
	if e != nil {
		return blLinkedError(e)
	}
	if a.Status != BLSurrenderApproved || a.ReviewedAt != b.SurrenderedAt {
		return tradeCorrupted()
	}
	return nil
}
func tradeSpecializedLinkedDelivery(e error) error {
	if e != nil && e.Error() == ErrDeliveryNotFound {
		return tradeCorrupted()
	}
	return tradeSpecializedLinked(e)
}
func loadTradeDeliveryContext(o *TradeOrder, b *BLContext, s *Shipment, rel *CustomsRelease) (*DeliveryReceipt, error) {
	if o == nil || b != nil && (b.BL == nil || b.Effective == nil) {
		return nil, tradeCorrupted()
	}
	r, res, e := readDeliveryReceipt(o.OrderID)
	if e != nil {
		if e.Error() == ErrDeliveryNotFound {
			if b != nil && b.BL.Status == BLStatusDelivered || s != nil && s.Status == ShipmentDelivered {
				return nil, tradeCorrupted()
			}
			if b != nil && s != nil && b.BL.Status == BLStatusSurrendered && s.Status == ShipmentArrived {
				if tradeNext(b.BL.Revision) != nil || tradeNext(s.Revision) != nil {
					return nil, tradeCorrupted()
				}
				if err := blAbsent(KeyBLHistory, versionField(b.BL.BLID, b.BL.Revision+1), ErrStateCorrupted); err != nil {
					return nil, err
				}
				if err := blAbsent(KeyShipmentEvent, versionField(s.ShipmentID, s.Revision+1), ErrStateCorrupted); err != nil {
					return nil, err
				}
			}
		}
		return nil, e
	}
	if b == nil || s == nil || rel == nil || b.BL.Status != BLStatusDelivered || s.Status != ShipmentDelivered || r.ContractVersion != o.Version || r.ShipmentID != s.ShipmentID || r.BLRef != tradeBLRef(b.Effective) || r.ReleaseID != rel.ReleaseID || r.ReleaseDataHash != rel.DataHash || r.CarrierID != o.CarrierID || r.RecipientID != o.ImporterID || r.Quantity != o.Quantity || r.QuantityUnit != o.QuantityUnit || r.DeliveryTime != b.BL.DeliveredAt || r.DeliveryTime != s.DeliveredAt || r.DeliveryTime < rel.ReleasedAt || r.DeliveryTime < b.BL.SurrenderedAt || r.DeliveryTime < s.ArrivedAt || res.ShipmentRevision != s.Revision || res.BLRevision != b.BL.Revision || r.CreatedAt != b.BL.UpdatedAt || r.CreatedAt != s.UpdatedAt {
		return nil, tradeCorrupted()
	}
	h, e := loadShipmentEvent(s, b.BL, s.Revision)
	if e != nil {
		return nil, e
	}
	if h.EventType != "DELIVERY" || h.EventID != res.EventID || h.DataHash != res.EventDataHash || h.EventTime != r.DeliveryTime || h.Location != r.DeliveryPlace || h.Description != r.Remarks || h.Evidence == nil || *h.Evidence != r.DocumentFile || h.BLRef != r.BLRef || h.RequestID != r.RequestID || h.TxID != r.TxID || h.Timestamp != r.CreatedAt {
		return nil, tradeCorrupted()
	}
	return r, nil
}
func (c *CrossBorderTradeContract) deliverGoods() protogo.Response {
	r, e := executeDeliverGoods()
	if e != nil {
		return sdk.Error(e.Error())
	}
	return sdk.Success(r)
}
func executeDeliverGoods() ([]byte, error) {
	var q DeliverGoodsRequest
	if e := decodeRequest(&q); e != nil {
		return nil, e
	}
	for _, id := range []string{q.DeliveryID, q.EventID, q.ShipmentID, q.BLID, q.ReleaseID} {
		if validateID(id) != nil {
			return nil, errors.New(ErrInvalidArgument)
		}
	}
	if q.ExpectedShipmentRevision < 1 || q.ExpectedBLRevision < 1 || q.ExpectedOrderRevision < 1 || q.DeliveryTime <= 0 || validateText(q.DeliveryPlace, MaxTextLength, true) != nil || validateText(q.Remarks, MaxDescriptionLength, false) != nil {
		return nil, errors.New(ErrInvalidArgument)
	}
	f := q.DocumentFile
	if e := normalizeTradePDF(&f, "delivery_receipts"); e != nil {
		return nil, e
	}
	c, e := getCallerIdentity()
	if e != nil {
		return nil, e
	}
	o, e := loadOrder(q.OrderID)
	if e != nil {
		return nil, e
	}
	if e = requireOrderCarrier(c, o); e != nil {
		return nil, e
	}
	ctx, e := newIdempotencyContext(c, q.RequestID, "DeliverGoods", q.OrderID, &q)
	if e != nil {
		return nil, e
	}
	data, yes, e := checkIdempotency(ctx)
	if e != nil {
		return nil, e
	}
	if yes {
		var res TradeOperationResult
		if json.Unmarshal(data, &res) != nil {
			return nil, tradeCorrupted()
		}
		x, e := loadTradeFulfillmentContext(o)
		if e != nil {
			return nil, e
		}
		r := x.Delivery
		if r == nil || r.DeliveryID != q.DeliveryID || r.ShipmentID != q.ShipmentID || r.BLRef.ID != q.BLID || r.ReleaseID != q.ReleaseID || r.DeliveryTime != q.DeliveryTime || r.DeliveryPlace != q.DeliveryPlace || r.Remarks != q.Remarks || r.DocumentFile != f || r.RequestID != q.RequestID || r.TxID != res.TxID || res.EventID != q.EventID || res.ShipmentRevision-1 != q.ExpectedShipmentRevision || res.BLRevision-1 != q.ExpectedBLRevision || res.OrderRevision-1 != q.ExpectedOrderRevision {
			return nil, tradeCorrupted()
		}
		return data, nil
	}
	if o.Status == OrderStatusCompleted {
		if _, e = loadTradeFulfillmentContext(o); e != nil {
			return nil, e
		}
		return nil, errors.New(ErrDeliveryAlreadyExists)
	}
	if e = tradeCurrent(o, o.Version); e != nil {
		return nil, e
	}
	x, e := requireTradeDeliveryEligibility(o)
	if e != nil {
		return nil, e
	}
	if e = precheckOrderCompletion(x); e != nil {
		return nil, e
	}
	b, s, rel := x.BL.BL, x.Shipment, x.Release
	if b.BLID != q.BLID || s.ShipmentID != q.ShipmentID || rel.ReleaseID != q.ReleaseID {
		return nil, errors.New(ErrInvalidArgument)
	}
	if o.Revision != q.ExpectedOrderRevision || b.Revision != q.ExpectedBLRevision || s.Revision != q.ExpectedShipmentRevision {
		return nil, errors.New(ErrRevisionConflict)
	}
	if e = tradeNext(b.Revision); e != nil {
		return nil, e
	}
	if e = tradeNext(s.Revision); e != nil {
		return nil, e
	}
	tx, e := getTransactionInfo()
	if e != nil {
		return nil, e
	}
	if q.DeliveryTime < s.LastEventAt || q.DeliveryTime < rel.ReleasedAt || q.DeliveryTime < b.SurrenderedAt || q.DeliveryTime > tx.Timestamp || tx.Timestamp < b.UpdatedAt || tx.Timestamp < s.UpdatedAt || tx.Timestamp < o.UpdatedAt {
		return nil, errors.New(ErrInvalidDeliveryTime)
	}
	prev, e := queryBLHistoryRecord(b, b.Revision)
	if e != nil {
		return nil, e
	}
	if prev.Action != "ApproveBLSurrender" {
		return nil, tradeCorrupted()
	}
	a, e := loadBLSurrender(b, prev.SurrenderID)
	if e != nil {
		return nil, e
	}
	if a.Status != BLSurrenderApproved {
		return nil, tradeCorrupted()
	}
	r := DeliveryReceipt{DeliveryID: q.DeliveryID, OrderID: o.OrderID, ContractVersion: o.Version, ShipmentID: s.ShipmentID, BLRef: tradeBLRef(x.BL.Effective), ReleaseID: rel.ReleaseID, ReleaseDataHash: rel.DataHash, SurrenderID: a.SurrenderID, CarrierID: c.IdentityID, RecipientID: o.ImporterID, Quantity: o.Quantity, QuantityUnit: o.QuantityUnit, DeliveryTime: q.DeliveryTime, DeliveryPlace: q.DeliveryPlace, Remarks: q.Remarks, DocumentFile: f, RequestID: q.RequestID, TxID: tx.TxID, CreatedAt: tx.Timestamp}
	r.DataHash, e = deliveryHash(r)
	if e != nil {
		return nil, e
	}
	h := ShipmentEvent{ShipmentID: s.ShipmentID, EventID: q.EventID, OrderID: o.OrderID, Sequence: s.Revision + 1, Revision: s.Revision + 1, EventType: "DELIVERY", OldStatus: s.Status, NewStatus: ShipmentDelivered, EventTime: r.DeliveryTime, Location: r.DeliveryPlace, Description: r.Remarks, BLRef: r.BLRef, Evidence: &f, OperatorID: c.IdentityID, OperatorRole: RoleCarrier, RequestID: q.RequestID, TxID: tx.TxID, Timestamp: tx.Timestamp}
	h.DataHash, e = shipmentEventHash(h)
	if e != nil {
		return nil, e
	}
	for _, k := range [][3]string{{KeyDeliveryReceipt, r.DeliveryID, ErrDeliveryAlreadyExists}, {KeyDeliveryUniqueOrder, o.OrderID, ErrDeliveryAlreadyExists}, {KeyShipmentEventUnique, h.EventID, ErrShipmentEventAlreadyExists}, {KeyShipmentEvent, versionField(s.ShipmentID, h.Sequence), ErrStateCorrupted}, {KeyBLHistory, versionField(b.BLID, b.Revision+1), ErrStateCorrupted}} {
		if e = blAbsent(k[0], k[1], k[2]); e != nil {
			return nil, e
		}
	}
	completion, e := buildOrderCompletion(x, &r)
	if e != nil {
		return nil, e
	}
	s.Revision++
	s.EventCount++
	s.Status = ShipmentDelivered
	s.DeliveredAt = r.DeliveryTime
	s.LastEventAt = r.DeliveryTime
	s.LastLocation = r.DeliveryPlace
	s.UpdatedAt = tx.Timestamp
	if e = createJSONState(KeyDeliveryReceipt, r.DeliveryID, &r); e != nil {
		return nil, e
	}
	if e = createJSONState(KeyDeliveryUniqueOrder, o.OrderID, r.DeliveryID); e != nil {
		return nil, e
	}
	if e = writeJSONState(KeyShipment, s.ShipmentID, s); e != nil {
		return nil, e
	}
	if e = createJSONState(KeyShipmentEvent, versionField(s.ShipmentID, h.Sequence), &h); e != nil {
		return nil, e
	}
	if e = createJSONState(KeyShipmentEventUnique, h.EventID, &ShipmentEventLocator{s.ShipmentID, h.Sequence}); e != nil {
		return nil, e
	}
	if e = applyBLDelivery(b, &r, tx); e != nil {
		return nil, e
	}
	if e = applyOrderCompletion(o, completion); e != nil {
		return nil, e
	}
	return saveTradeResult(TradeOperationResult{OrderStatus: o.Status, OrderRevision: o.Revision, CompletionHash: completion.DataHash, SettlementID: completion.SettlementID, OrderID: o.OrderID, ContractVersion: o.Version, EntityType: "DELIVERY", EntityID: r.DeliveryID, DeliveryID: r.DeliveryID, Status: ShipmentDelivered, Version: b.Version, Revision: s.Revision, ShipmentID: s.ShipmentID, ShipmentStatus: s.Status, ShipmentRevision: s.Revision, BLID: b.BLID, BLStatus: b.Status, BLRevision: b.Revision, ReleaseID: rel.ReleaseID, EntityDataHash: r.DataHash, EventID: h.EventID, EventDataHash: h.DataHash, RequestID: q.RequestID, TxID: tx.TxID}, ctx, tx)
}
func applyBLDelivery(b *BillOfLading, r *DeliveryReceipt, tx *TransactionInfo) error {
	if b.Status != BLStatusSurrendered || b.HolderID != "" || b.TransferCount != 2 || blPendingError(b) != nil {
		return tradeCorrupted()
	}
	b.Revision++
	b.Status = BLStatusDelivered
	b.DeliveredAt = r.DeliveryTime
	b.UpdatedAt = tx.Timestamp
	h := BLHistory{BLID: b.BLID, OrderID: b.OrderID, Action: "DeliverGoods", OldStatus: BLStatusSurrendered, NewStatus: BLStatusDelivered, OldConfirmationStatus: b.ConfirmationStatus, NewConfirmationStatus: b.ConfirmationStatus, OldDataHash: r.BLRef.DataHash, NewDataHash: r.BLRef.DataHash, OperatorID: r.CarrierID, OperatorRole: RoleCarrier, RequestID: r.RequestID, TxID: r.TxID, Revision: b.Revision, OldVersion: b.Version, NewVersion: b.Version, Timestamp: tx.Timestamp}
	if e := writeJSONState(KeyBL, b.BLID, b); e != nil {
		return e
	}
	return createJSONState(KeyBLHistory, versionField(b.BLID, b.Revision), &h)
}
