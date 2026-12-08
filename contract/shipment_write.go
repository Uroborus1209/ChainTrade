package main

import (
	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"
)

func (c *CrossBorderTradeContract) shipmentWrite(m string) protogo.Response {
	r, e := executeShipmentWrite(m)
	if e != nil {
		return sdk.Error(e.Error())
	}
	return sdk.Success(r)
}
func executeShipmentWrite(m string) ([]byte, error) {
	kind := shipmentKind(m)
	if kind == "" {
		return nil, errors.New(ErrInvalidMethod)
	}
	var cr CreateShipmentRequest
	var q ShipmentEventRequest
	var payload interface{}
	var base TradeRequestBase
	var sid, eid string
	var expectedBL int64
	if kind == "CREATE_SHIPMENT" {
		if e := decodeRequest(&cr); e != nil {
			return nil, e
		}
		base = cr.TradeRequestBase
		sid, eid, expectedBL = cr.ShipmentID, cr.EventID, cr.ExpectedBLRevision
		payload = &cr
		if validateID(cr.BLID) != nil || expectedBL < 1 {
			return nil, errors.New(ErrInvalidArgument)
		}
	} else {
		if e := decodeRequest(&q); e != nil {
			return nil, e
		}
		base = q.TradeRequestBase
		sid, eid, expectedBL = q.ShipmentID, q.EventID, q.ExpectedBLRevision
		payload = &q
		if q.ExpectedRevision < 1 || q.EventTime <= 0 || (kind != "REMARK" && expectedBL < 1) || (kind == "REMARK" && (expectedBL != 0 || q.Location != "")) || validateText(q.Location, MaxTextLength, kind != "REMARK") != nil || validateText(q.Description, MaxDescriptionLength, kind == "REMARK") != nil {
			return nil, errors.New(ErrInvalidArgument)
		}
	}
	if validateID(sid) != nil || validateID(eid) != nil {
		return nil, errors.New(ErrInvalidArgument)
	}
	caller, e := getCallerIdentity()
	if e != nil {
		return nil, e
	}
	o, e := loadOrder(base.OrderID)
	if e != nil {
		return nil, e
	}
	if e = requireOrderCarrier(caller, o); e != nil {
		return nil, e
	}
	ctx, e := newIdempotencyContext(caller, base.RequestID, m, base.OrderID, payload)
	if e != nil {
		return nil, e
	}
	replay, yes, e := checkIdempotency(ctx)
	if e != nil {
		return nil, e
	}
	if yes {
		var r TradeOperationResult
		if json.Unmarshal(replay, &r) != nil || r.EntityID != sid || r.EventID != eid || (kind == "CREATE_SHIPMENT" && r.BLID != cr.BLID) || (kind != "CREATE_SHIPMENT" && (q.ExpectedRevision == math.MaxInt64 || r.Revision != q.ExpectedRevision+1)) {
			return nil, errors.New(ErrStateCorrupted)
		}
		b, e := loadBL(r.BLID)
		if e != nil {
			return nil, blLinkedError(e)
		}
		s, e := loadOrderShipmentContext(o, b)
		if e != nil {
			if e.Error() == ErrShipmentNotFound {
				return nil, errors.New(ErrStateCorrupted)
			}
			return nil, blLinkedError(e)
		}
		h, e := loadShipmentEvent(s, b, r.Revision)
		if e != nil {
			return nil, e
		}
		if s.ShipmentID != sid || h.EventID != eid || h.RequestID != base.RequestID || h.TxID != r.TxID || h.EventType != kind {
			return nil, errors.New(ErrStateCorrupted)
		}
		if e = checkShipmentEventPredecessor(s, b, h); e != nil {
			return nil, e
		}
		if kind != "CREATE_SHIPMENT" {
			var evidence *DocumentFile
			if q.Evidence != nil {
				f := *q.Evidence
				if normalizeTradePDF(&f, "shipment_evidence") != nil {
					return nil, errors.New(ErrStateCorrupted)
				}
				evidence = &f
			}
			if h.EventTime != q.EventTime || h.Description != q.Description || (kind != "REMARK" && h.Location != strings.TrimSpace(q.Location)) || !reflect.DeepEqual(h.Evidence, evidence) {
				return nil, errors.New(ErrStateCorrupted)
			}
		}
		return replay, nil
	}
	if e = requireOrderStatus(o, OrderStatusConfirmed); e != nil {
		return nil, e
	}
	c, e := loadOrderBLContext(o)
	if e != nil {
		return nil, e
	}
	b, v := c.BL, c.Effective
	if b.Status != BLStatusIssued && b.Status != BLStatusSurrendered {
		return nil, errors.New(ErrInvalidShipmentStatus)
	}
	if kind == "CREATE_SHIPMENT" && cr.BLID != b.BLID {
		return nil, errors.New(ErrInvalidArgument)
	}
	if kind != "REMARK" && expectedBL != b.Revision {
		return nil, errors.New(ErrRevisionConflict)
	}
	tx, e := getTransactionInfo()
	if e != nil {
		return nil, e
	}
	if tx.Timestamp < b.UpdatedAt || tx.Timestamp < o.UpdatedAt {
		return nil, errors.New(ErrInvalidShipmentEventTime)
	}
	s, e := loadOrderShipmentContext(o, b)
	create := kind == "CREATE_SHIPMENT"
	if create {
		if e == nil {
			return nil, errors.New(ErrShipmentAlreadyExists)
		}
		if e.Error() != ErrShipmentNotFound {
			return nil, e
		}
		if e = blAbsent(KeyShipment, sid, ErrShipmentAlreadyExists); e != nil {
			return nil, e
		}
		s = &Shipment{ShipmentID: sid, OrderID: o.OrderID, ContractVersion: o.Version, BLID: b.BLID, CarrierID: o.CarrierID, ImporterID: o.ImporterID, InitialBLRef: tradeBLRef(v), InitialOnBoardAt: v.OnBoardDate, CreatedAt: tx.Timestamp}
	} else {
		if e != nil {
			return nil, e
		}
		if s.ShipmentID != sid {
			return nil, errors.New(ErrShipmentNotFound)
		}
		if s.Revision != q.ExpectedRevision {
			return nil, errors.New(ErrRevisionConflict)
		}
		if tx.Timestamp < s.UpdatedAt {
			return nil, errors.New(ErrInvalidShipmentEventTime)
		}
	}
	next, ok := shipmentTransition(kind, s.Status)
	if !ok {
		return nil, errors.New(ErrInvalidShipmentStatus)
	}
	if s.Revision >= math.MaxInt64-1 {
		return nil, errors.New(ErrStateCorrupted)
	}
	if e = blAbsent(KeyShipmentEventUnique, eid, ErrShipmentEventAlreadyExists); e != nil {
		return nil, e
	}
	h := ShipmentEvent{ShipmentID: sid, EventID: eid, OrderID: o.OrderID, Sequence: s.Revision + 1, Revision: s.Revision + 1, EventType: kind, OldStatus: s.Status, NewStatus: next, BLRef: tradeBLRef(v), OperatorID: caller.IdentityID, OperatorRole: caller.Role, RequestID: base.RequestID, TxID: tx.TxID, Timestamp: tx.Timestamp}
	if create {
		h.EventTime = v.OnBoardDate
		h.Location = v.PortOfLoading
	} else {
		h.EventTime = q.EventTime
		h.Location = strings.TrimSpace(q.Location)
		h.Description = q.Description
		if kind == "REMARK" {
			h.Location = s.LastLocation
		}
		if q.Evidence != nil {
			f := *q.Evidence
			if e = normalizeTradePDF(&f, "shipment_evidence"); e != nil {
				return nil, e
			}
			h.Evidence = &f
		}
	}
	if h.EventTime <= 0 || h.EventTime < s.LastEventAt || h.EventTime > tx.Timestamp {
		return nil, errors.New(ErrInvalidShipmentEventTime)
	}
	switch kind {
	case "DEPARTURE":
		if h.EventTime < v.OnBoardDate {
			return nil, errors.New(ErrInvalidShipmentEventTime)
		}
		if h.Location != v.PortOfLoading {
			return nil, errors.New(ErrShipmentPortMismatch)
		}
		s.DepartedAt = h.EventTime
	case "ARRIVAL":
		if h.Location != v.PortOfDischarge {
			return nil, errors.New(ErrShipmentPortMismatch)
		}
		s.ArrivedAt = h.EventTime
	}
	field := versionField(sid, h.Sequence)
	if e = blAbsent(KeyShipmentEvent, field, ErrStateCorrupted); e != nil {
		return nil, e
	}
	milestone := kind == "DEPARTURE" || kind == "ARRIVAL"
	if milestone {
		if e = blAbsent(KeyShipmentMilestone, sid+":"+kind, ErrStateCorrupted); e != nil {
			return nil, e
		}
	}
	s.Status = next
	s.Revision = h.Sequence
	s.EventCount = h.Sequence
	s.LastEventAt = h.EventTime
	s.LastLocation = h.Location
	s.UpdatedAt = tx.Timestamp
	h.DataHash, e = shipmentEventHash(h)
	if e != nil {
		return nil, e
	}
	r := TradeOperationResult{OrderID: o.OrderID, ContractVersion: o.Version, EntityType: "SHIPMENT", EntityID: sid, Status: next, Revision: s.Revision, EventID: eid, EventDataHash: h.DataHash, BLID: b.BLID, ShipmentID: sid, ShipmentStatus: next, ShipmentRevision: s.Revision, RequestID: base.RequestID, TxID: tx.TxID}
	if !validTradeReplay(m, &r) {
		return nil, errors.New(ErrInternal)
	}
	data, e := json.Marshal(r)
	if e != nil {
		return nil, e
	}
	if create {
		if e = createJSONState(KeyShipment, sid, s); e != nil {
			return nil, e
		}
		if e = createJSONState(KeyShipmentUniqueOrder, o.OrderID, sid); e != nil {
			return nil, e
		}
		if e = createJSONState(KeyShipmentUniqueBL, b.BLID, sid); e != nil {
			return nil, e
		}
		if e = createJSONState(KeyShipmentOrderWitness, o.OrderID, sid); e != nil {
			return nil, e
		}
	} else {
		if e = writeJSONState(KeyShipment, sid, s); e != nil {
			return nil, e
		}
	}
	if e = createJSONState(KeyShipmentEvent, field, &h); e != nil {
		return nil, e
	}
	if e = createJSONState(KeyShipmentEventUnique, eid, &ShipmentEventLocator{ShipmentID: sid, Sequence: h.Sequence}); e != nil {
		return nil, e
	}
	if milestone {
		if e = createJSONState(KeyShipmentMilestone, sid+":"+kind, h.Sequence); e != nil {
			return nil, e
		}
	}
	if e = createRequestRecord(&OrderRequestRecord{RequestID: ctx.RequestID, CallerID: ctx.CallerID, Method: m, OrderID: o.OrderID, PayloadHash: ctx.PayloadHash, Result: string(data), TxID: tx.TxID, CreatedAt: tx.Timestamp}); e != nil {
		return nil, e
	}
	return data, nil
}
