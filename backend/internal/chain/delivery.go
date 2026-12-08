package chain

import (
	"bytes"
	"context"
	"encoding/json"
)

func IsDeliveryMethod(m string) bool { return m == "DeliverGoods" }
func DeliveryReader(role, m string) bool {
	if role != "exporter" && role != "importer" && role != "bank" && role != "carrier" {
		return false
	}
	switch m {
	case "GetDeliveryReceipt", "GetDeliveryByOrder", "VerifyDeliveryHash", "GetDeliveryEligibility", "GetTradeLifecycleStatus", "GetOrderCompletionEligibility":
		return true
	}
	return false
}

type DeliveryQuery struct {
	OrderID    string `json:"order_id"`
	DeliveryID string `json:"delivery_id,omitempty"`
	FileHash   string `json:"file_hash,omitempty"`
	DataHash   string `json:"data_hash,omitempty"`
}

func (m *Manager) DeliveryRead(ctx context.Context, role, method string, q DeliveryQuery) (json.RawMessage, error) {
	if !DeliveryReader(role, method) || !validID(q.OrderID) || q.DeliveryID != "" && !validID(q.DeliveryID) || q.FileHash != "" && !txPattern.MatchString(q.FileHash) || q.DataHash != "" && !txPattern.MatchString(q.DataHash) || q.FileHash != "" && q.DataHash != "" {
		return nil, ErrProtocol
	}
	return m.orderRead(ctx, role, method, q)
}

type DeliveryReceipt struct {
	DeliveryID      string      `json:"delivery_id"`
	OrderID         string      `json:"order_id"`
	ContractVersion int64       `json:"contract_version"`
	ShipmentID      string      `json:"shipment_id"`
	BLRef           ShipmentRef `json:"bl_ref"`
	ReleaseID       string      `json:"release_id"`
	ReleaseDataHash string      `json:"release_data_hash"`
	SurrenderID     string      `json:"surrender_id"`
	CarrierID       string      `json:"carrier_id"`
	RecipientID     string      `json:"recipient_id"`
	Quantity        int64       `json:"quantity"`
	QuantityUnit    string      `json:"quantity_unit"`
	DeliveryTime    int64       `json:"delivery_time"`
	DeliveryPlace   string      `json:"delivery_place"`
	Remarks         string      `json:"remarks"`
	DocumentFile
	DataHash  string `json:"data_hash"`
	RequestID string `json:"request_id"`
	TxID      string `json:"tx_id"`
	CreatedAt int64  `json:"created_at"`
}
type CompletionRecord struct {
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
type DeliveryResult struct {
	ShipmentResult
	OrderStatus    string `json:"order_status"`
	OrderRevision  int64  `json:"order_revision"`
	CompletionHash string `json:"completion_hash"`
	SettlementID   string `json:"settlement_id"`
	EntityDataHash string `json:"entity_data_hash"`
	DeliveryID     string `json:"delivery_id"`
	ReleaseID      string `json:"release_id"`
	BLStatus       string `json:"bl_status"`
	BLRevision     int64  `json:"bl_revision"`
}
type deliveryRequest struct {
	DeliveryID       string `json:"delivery_id"`
	EventID          string `json:"event_id"`
	ShipmentID       string `json:"shipment_id"`
	BLID             string `json:"bl_id"`
	ReleaseID        string `json:"release_id"`
	OrderRevision    int64  `json:"expected_order_revision"`
	BLRevision       int64  `json:"expected_bl_revision"`
	ShipmentRevision int64  `json:"expected_shipment_revision"`
	Time             int64  `json:"delivery_time"`
	Place            string `json:"delivery_place"`
	Remarks          string `json:"remarks"`
	DocumentFile
}

func ParseDelivery(raw []byte, q DeliveryQuery) (DeliveryReceipt, error) {
	var d DeliveryReceipt
	if json.Unmarshal(raw, &d) != nil {
		return d, ErrProtocol
	}
	h := d.DataHash
	d.DataHash = ""
	calc := presentationHash(d)
	d.DataHash = h
	if d.OrderID != q.OrderID || q.DeliveryID != "" && d.DeliveryID != q.DeliveryID || !validID(d.DeliveryID) || !validID(d.CarrierID) || !validID(d.RecipientID) || !validID(d.SurrenderID) || !validID(d.ReleaseID) || !validID(d.ShipmentID) || !validID(d.BLRef.ID) || d.BLRef.Version < 1 || !txPattern.MatchString(d.BLRef.DataHash) || !txPattern.MatchString(d.ReleaseDataHash) || d.ContractVersion < 1 || d.Quantity < 1 || d.DeliveryTime < 1 || d.CreatedAt < d.DeliveryTime || !txPattern.MatchString(h) || h != calc || !txPattern.MatchString(d.Hash) || d.URI != "delivery_receipts/"+d.Hash+".pdf" || d.Name == "" || !validID(d.RequestID) || !txPattern.MatchString(d.TxID) {
		return d, ErrUnconfirmed
	}
	return d, nil
}
func deliveryMatch(c Command, tx, actor string, raw []byte, query func(string, any) (json.RawMessage, error)) (DeliveryResult, DeliveryReceipt, error) {
	var r DeliveryResult
	var d DeliveryReceipt
	var p deliveryRequest
	if json.Unmarshal(raw, &r) != nil || json.Unmarshal(c.Payload, &p) != nil || r.OrderID != c.BusinessID || r.RequestID != c.RequestID || r.TxID != tx || r.EntityType != "DELIVERY" || r.EntityID != p.DeliveryID || r.DeliveryID != p.DeliveryID || r.ReleaseID != p.ReleaseID || r.ShipmentID != p.ShipmentID || r.BLID != p.BLID || r.EventID != p.EventID || r.Version < 1 || r.ContractVersion < 1 || r.OrderStatus != "COMPLETED" || r.BLStatus != "DELIVERED" || r.Status != "DELIVERED" || r.ShipmentStatus != r.Status || r.Revision != r.ShipmentRevision || r.OrderRevision-1 != p.OrderRevision || r.BLRevision-1 != p.BLRevision || r.ShipmentRevision-1 != p.ShipmentRevision || !validID(r.SettlementID) || !txPattern.MatchString(r.CompletionHash) {
		return r, d, ErrUnconfirmed
	}
	v, e := query("GetDeliveryReceipt", DeliveryQuery{OrderID: r.OrderID, DeliveryID: r.DeliveryID})
	if e != nil {
		return r, d, ErrUnconfirmed
	}
	d, e = ParseDelivery(v, DeliveryQuery{OrderID: r.OrderID, DeliveryID: r.DeliveryID})
	if e != nil || d.CarrierID != actor || d.RequestID != c.RequestID || d.TxID != tx || d.DataHash != r.EntityDataHash || d.ContractVersion != r.ContractVersion || d.BLRef.ID != p.BLID || d.BLRef.Version != r.Version || d.ShipmentID != p.ShipmentID || d.ReleaseID != p.ReleaseID || d.DocumentFile != p.DocumentFile || d.DeliveryTime != p.Time || d.DeliveryPlace != p.Place || d.Remarks != p.Remarks {
		return r, d, ErrUnconfirmed
	}
	v, e = query("GetShipmentEvent", RegShipmentQuery{OrderID: r.OrderID, ShipmentID: r.ShipmentID, EventID: r.EventID})
	var h ShipmentEvent
	if e != nil || json.Unmarshal(v, &h) != nil || h.OrderID != r.OrderID || h.ShipmentID != r.ShipmentID || h.EventID != r.EventID || h.Revision != r.Revision || h.Sequence != r.Revision || h.EventType != "DELIVERY" || h.OldStatus != "ARRIVED" || h.NewStatus != "DELIVERED" || h.RequestID != c.RequestID || h.TxID != tx || h.OperatorID != actor || h.OperatorRole != "CARRIER" || h.BLRef != d.BLRef || h.EventTime != d.DeliveryTime || h.Location != d.DeliveryPlace || h.Description != d.Remarks || h.Evidence == nil || *h.Evidence != d.DocumentFile || h.Timestamp != d.CreatedAt || h.DataHash != r.EventDataHash || ShipmentEventHash(h) != h.DataHash {
		return r, d, ErrUnconfirmed
	}
	v, e = query("GetBLHistory", BLQuery{OrderID: r.OrderID, BLID: r.BLID, StartRevision: r.BLRevision, Limit: 1})
	var page struct {
		Items []BLEvent `json:"items"`
	}
	if e != nil || json.Unmarshal(v, &page) != nil || len(page.Items) != 1 {
		return r, d, ErrUnconfirmed
	}
	b := page.Items[0]
	if b.OrderID != r.OrderID || b.BLID != r.BLID || b.Revision != r.BLRevision || b.Action != "DeliverGoods" || b.OldStatus != "SURRENDERED" || b.Status != "DELIVERED" || b.OldVersion != r.Version || b.NewVersion != r.Version || b.OldDataHash != d.BLRef.DataHash || b.DataHash != d.BLRef.DataHash || b.Operator != actor || b.Role != "CARRIER" || b.TxID != tx || b.RequestID != c.RequestID || b.At != d.CreatedAt || b.Holder != "" || b.OldHolder != "" || b.Confirmation != "ACCEPTED" || b.OldConfirmation != "ACCEPTED" {
		return r, d, ErrUnconfirmed
	}
	return r, d, nil
}
func completionMatch(raw []byte, r DeliveryResult, d DeliveryReceipt) error {
	var v struct {
		Completion  *CompletionRecord `json:"completion"`
		OrderStatus string            `json:"order_status"`
		Completed   bool              `json:"is_order_completed"`
	}
	if json.Unmarshal(raw, &v) != nil || v.Completion == nil || v.OrderStatus != "COMPLETED" || !v.Completed {
		return ErrUnconfirmed
	}
	x := *v.Completion
	h := x.DataHash
	x.DataHash = ""
	if h != r.CompletionHash || presentationHash(x) != h || x.OrderID != r.OrderID || x.ContractVersion != r.ContractVersion || x.NewOrderRevision != r.OrderRevision || x.OldOrderRevision != r.OrderRevision-1 || x.SettlementID != r.SettlementID || !txPattern.MatchString(x.SettlementHash) || x.DeliveryID != d.DeliveryID || x.DeliveryHash != d.DataHash || x.BLID != r.BLID || x.BLVersion != r.Version || x.BLRevision != r.BLRevision || x.ShipmentID != r.ShipmentID || x.ShipmentRevision != r.ShipmentRevision || x.CompletedAt != d.CreatedAt || x.RequestID != d.RequestID || x.TxID != d.TxID {
		return ErrUnconfirmed
	}
	return nil
}
func (g *Transactions) verifyDelivery(ctx context.Context, role, tx string, c Command) (Evidence, error) {
	var out Evidence
	var r DeliveryResult
	var d DeliveryReceipt
	var rec Response
	if role != "carrier" || !c.Valid(role) || !txPattern.MatchString(tx) {
		return out, ErrProtocol
	}
	_, e := g.manager.use(ctx, role, func(t Transport, a Caller) (json.RawMessage, error) {
		x, ok := t.(ledgerTransport)
		if !ok {
			return nil, ErrTransport
		}
		v, e := x.committedOrder(c.Method, tx, c.Payload, a.Org)
		if e != nil || v.TxID != tx || !v.HasContract {
			return nil, ErrUnconfirmed
		}
		if v.Code != 0 || v.ContractCode != 0 {
			if !errorCode.Match(v.Result) || len(v.Result) > 128 {
				return nil, ErrUnconfirmed
			}
			out = Evidence{TxID: tx, Outcome: "REJECTED", ErrorCode: string(v.Result)}
			return nil, nil
		}
		rec = v
		query := func(m string, q any) (json.RawMessage, error) {
			p, _ := json.Marshal(q)
			return run(t, m, map[string][]byte{"data": p})
		}
		r, d, e = deliveryMatch(c, tx, a.Identity.ID, v.Result, query)
		return nil, e
	})
	if e != nil || out.Outcome == "REJECTED" {
		return out, e
	}
	_, e = g.manager.use(ctx, "exporter", func(t Transport, a Caller) (json.RawMessage, error) {
		q := func(m string, v any) (json.RawMessage, error) {
			p, _ := json.Marshal(v)
			return run(t, m, map[string][]byte{"data": p})
		}
		raw, e := q("GetTradeOrder", map[string]string{"order_id": r.OrderID})
		var o struct {
			ID       string `json:"order_id"`
			Exporter string `json:"exporter_id"`
			Importer string `json:"importer_id"`
			Carrier  string `json:"carrier_id"`
			Status   string `json:"status"`
			Version  int64  `json:"version"`
			Revision int64  `json:"revision"`
			Quantity int64  `json:"quantity"`
			Unit     string `json:"quantity_unit"`
		}
		if e != nil || json.Unmarshal(raw, &o) != nil || o.ID != r.OrderID || o.Exporter != a.Identity.ID || o.Carrier != d.CarrierID || o.Importer != d.RecipientID || o.Status != "COMPLETED" || o.Version != r.ContractVersion || o.Revision != r.OrderRevision || o.Quantity != d.Quantity || o.Unit != d.QuantityUnit {
			return nil, ErrUnconfirmed
		}
		raw, e = q("GetTradeLifecycleStatus", DeliveryQuery{OrderID: r.OrderID})
		if e != nil || completionMatch(raw, r, d) != nil {
			return nil, ErrUnconfirmed
		}
		var view struct {
			Completion *CompletionRecord `json:"completion"`
		}
		if json.Unmarshal(raw, &view) != nil || view.Completion == nil {
			return nil, ErrUnconfirmed
		}
		raw, e = q("GetSettlement", PresentationQuery{OrderID: r.OrderID, SettlementID: r.SettlementID})
		var sr SettlementReceipt
		if e != nil || json.Unmarshal(raw, &sr) != nil || sr.SettlementID != r.SettlementID || sr.OrderID != r.OrderID || sr.ContractVersion != r.ContractVersion || sr.BLID != r.BLID || sr.BLVersion != r.Version || sr.BLDataHash != d.BLRef.DataHash || sr.DataHash != view.Completion.SettlementHash || sr.Mode != "SIMULATED" || sr.Status != "SETTLED" || sr.SettledAt > d.DeliveryTime {
			return nil, ErrUnconfirmed
		}
		hash := sr.DataHash
		sr.DataHash = ""
		if presentationHash(sr) != hash {
			return nil, ErrUnconfirmed
		}
		raw, e = q("ListOrderHistory", map[string]any{"order_id": r.OrderID, "start_sequence": r.OrderRevision, "limit": 1})
		var hist struct {
			Items []struct {
				OrderID     string `json:"order_id"`
				Sequence    int64  `json:"sequence"`
				Operation   string `json:"operation"`
				Operator    string `json:"operator_id"`
				OldStatus   string `json:"old_status"`
				Status      string `json:"new_status"`
				OldVersion  int64  `json:"old_version"`
				Version     int64  `json:"new_version"`
				OldRevision int64  `json:"old_revision"`
				Revision    int64  `json:"new_revision"`
				RelatedID   string `json:"related_id"`
				RequestID   string `json:"request_id"`
				TxID        string `json:"tx_id"`
				At          int64  `json:"timestamp"`
			} `json:"items"`
		}
		if e != nil || json.Unmarshal(raw, &hist) != nil || len(hist.Items) != 1 {
			return nil, ErrUnconfirmed
		}
		h := hist.Items[0]
		if h.OrderID != r.OrderID || h.Sequence != r.OrderRevision || h.Operation != "COMPLETE" || h.Operator != d.CarrierID || h.OldStatus != "CONFIRMED" || h.Status != "COMPLETED" || h.OldVersion != r.ContractVersion || h.Version != r.ContractVersion || h.OldRevision != r.OrderRevision-1 || h.Revision != r.OrderRevision || h.RelatedID != d.DeliveryID || h.RequestID != r.RequestID || h.TxID != r.TxID || h.At != d.CreatedAt {
			return nil, ErrUnconfirmed
		}
		out = Evidence{TxID: tx, Outcome: "SUCCESS", Result: bytes.Clone(rec.Result)}
		return nil, nil
	})
	return out, e
}
