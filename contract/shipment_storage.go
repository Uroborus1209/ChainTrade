package main

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"unicode"
)

func tradeBLRef(v *BLVersion) TradeVersionRef {
	return TradeVersionRef{ID: v.BLID, Version: v.Version, DataHash: v.DataHash}
}
func shipmentEventHash(h ShipmentEvent) (string, error) { h.DataHash = ""; return hashJSON(h) }
func normalizeTradePDF(f *DocumentFile, prefix string) error {
	if f == nil {
		return errors.New(ErrInvalidArgument)
	}
	f.FileHash = strings.ToLower(f.FileHash)
	if f.FileURI != prefix+"/"+f.FileHash+".pdf" {
		return errors.New(ErrInvalidArgument)
	}
	if e := validatePDFInfo(f.FileHash, f.FileName, "contracts/"+f.FileHash+".pdf"); e != nil {
		return e
	}
	for _, r := range f.FileName {
		if unicode.IsControl(r) {
			return errors.New(ErrInvalidArgument)
		}
	}
	return nil
}
func shipmentTransition(kind, old string) (string, bool) {
	switch kind {
	case "CREATE_SHIPMENT":
		if old == "" {
			return ShipmentOnBoard, true
		}
	case "DEPARTURE":
		if old == ShipmentOnBoard {
			return ShipmentDeparted, true
		}
	case "TRANSIT":
		if old == ShipmentDeparted || old == ShipmentInTransit {
			return ShipmentInTransit, true
		}
	case "ARRIVAL":
		if old == ShipmentDeparted || old == ShipmentInTransit {
			return ShipmentArrived, true
		}
	case "DELIVERY":
		if old == ShipmentArrived {
			return ShipmentDelivered, true
		}
	case "REMARK":
		if old == ShipmentOnBoard || old == ShipmentDeparted || old == ShipmentInTransit || old == ShipmentArrived {
			return old, true
		}
	}
	return "", false
}
func shipmentMethod(kind string) string {
	switch kind {
	case "CREATE_SHIPMENT":
		return "CreateShipment"
	case "DEPARTURE":
		return "RecordDeparture"
	case "TRANSIT":
		return "RecordTransitEvent"
	case "ARRIVAL":
		return "RecordArrival"
	case "DELIVERY":
		return "DeliverGoods"
	case "REMARK":
		return "RecordShipmentRemark"
	}
	return ""
}
func shipmentKind(m string) string {
	for _, k := range []string{"CREATE_SHIPMENT", "DEPARTURE", "TRANSIT", "ARRIVAL", "REMARK"} {
		if shipmentMethod(k) == m {
			return k
		}
	}
	return ""
}
func isTradeBusinessWrite(m string) bool {
	return m == "DeliverGoods" || shipmentKind(m) != "" || inspectionMethod(m) || originMethod(m) || customsMethod(m) || m == "ReleaseCustoms"
}
func validTradeReplay(m string, r *TradeOperationResult) bool {
	if m == "DeliverGoods" {
		return validDeliveryReplay(r)
	}
	if r == nil || r.OrderStatus != "" || r.OrderRevision != 0 || r.CompletionHash != "" || r.SettlementID != "" {
		return false
	}
	if customsMethod(m) {
		return validCustomsReplay(m, r)
	}
	if m == "ReleaseCustoms" {
		return validReleaseReplay(r)
	}
	if inspectionMethod(m) || originMethod(m) {
		return validInspectionOriginReplay(m, r)
	}
	if r == nil || r.EntityType != "SHIPMENT" || validateID(r.EntityID) != nil || r.EntityID != r.ShipmentID || r.Revision < 1 || r.Revision != r.ShipmentRevision || r.Status != r.ShipmentStatus || r.ContractVersion < 1 || validateID(r.BLID) != nil || validateID(r.EventID) != nil || validatePDFHash(r.EventDataHash) != nil || r.Version != 0 || r.ApplicationDataHash != "" || r.EntityDataHash != "" || r.ReportDataHash != "" || r.BLRevision != 0 || r.BLStatus != "" || r.ApplicationID != "" || r.ApplicationStatus != "" || r.ApplicationRevision != 0 || r.ReportID != "" || r.DocumentID != "" || r.ReleaseID != "" || r.DeliveryID != "" {
		return false
	}
	switch m {
	case "CreateShipment":
		return r.Revision == 1 && r.Status == ShipmentOnBoard
	case "RecordDeparture":
		return r.Revision >= 2 && r.Status == ShipmentDeparted
	case "RecordTransitEvent":
		return r.Revision >= 3 && r.Status == ShipmentInTransit
	case "RecordArrival":
		return r.Revision >= 3 && r.Status == ShipmentArrived
	case "RecordShipmentRemark":
		return r.Revision >= 2 && (r.Status == ShipmentOnBoard || r.Status == ShipmentDeparted || r.Status == ShipmentInTransit || r.Status == ShipmentArrived)
	}
	return false
}
func loadShipmentEvent(s *Shipment, b *BillOfLading, n int64) (*ShipmentEvent, error) {
	bad := errors.New(ErrStateCorrupted)
	if s == nil || b == nil || n < 1 || n > s.EventCount {
		return nil, bad
	}
	var h ShipmentEvent
	ok, e := readJSONState(KeyShipmentEvent, versionField(s.ShipmentID, n), &h)
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, bad
	}
	hash, e := shipmentEventHash(h)
	if e != nil {
		return nil, e
	}
	status, legal := shipmentTransition(h.EventType, h.OldStatus)
	if !legal || status != h.NewStatus || h.ShipmentID != s.ShipmentID || h.OrderID != s.OrderID || h.Sequence != n || h.Revision != n || n < 1 || n > s.EventCount || validateID(h.EventID) != nil || h.DataHash != hash || h.OperatorID != s.CarrierID || h.OperatorRole != RoleCarrier || validateID(h.RequestID) != nil || h.TxID == "" || h.EventTime <= 0 || h.EventTime > h.Timestamp || h.Timestamp < s.CreatedAt || h.Timestamp > s.UpdatedAt || h.BLRef.ID != b.BLID || validateText(h.Location, MaxTextLength, true) != nil || validateText(h.Description, MaxDescriptionLength, h.EventType == "REMARK") != nil {
		return nil, bad
	}
	v, e := loadBLVersion(b, h.BLRef.Version)
	if e != nil {
		return nil, e
	}
	if tradeBLRef(v) != h.BLRef || v.CreatedAt > h.Timestamp {
		return nil, bad
	}
	if h.EventType == "CREATE_SHIPMENT" && (n != 1 || h.EventTime != v.OnBoardDate || h.Location != v.PortOfLoading || h.Evidence != nil || h.Description != "") {
		return nil, bad
	}
	if h.EventType != "CREATE_SHIPMENT" && n == 1 {
		return nil, bad
	}
	if h.EventType == "DEPARTURE" && (h.EventTime < v.OnBoardDate || h.Location != v.PortOfLoading) {
		return nil, bad
	}
	if h.EventType == "ARRIVAL" && h.Location != v.PortOfDischarge {
		return nil, bad
	}
	if h.EventType == "DELIVERY" && h.Evidence == nil {
		return nil, bad
	}
	if h.Evidence != nil {
		f := *h.Evidence
		prefix := "shipment_evidence"
		if h.EventType == "DELIVERY" {
			prefix = "delivery_receipts"
		}
		if normalizeTradePDF(&f, prefix) != nil || f != *h.Evidence {
			return nil, bad
		}
	}
	var loc ShipmentEventLocator
	ok, e = readJSONState(KeyShipmentEventUnique, h.EventID, &loc)
	if e != nil {
		return nil, e
	}
	if !ok || loc.ShipmentID != s.ShipmentID || loc.Sequence != n {
		return nil, bad
	}
	rec, ok, e := loadRequestRecord(h.OperatorID, h.RequestID)
	if e != nil {
		return nil, e
	}
	var r TradeOperationResult
	if !ok || rec.Method != shipmentMethod(h.EventType) || rec.OrderID != s.OrderID || rec.TxID != h.TxID || rec.CreatedAt != h.Timestamp || validatePDFHash(rec.PayloadHash) != nil || json.Unmarshal([]byte(rec.Result), &r) != nil || !validTradeReplay(rec.Method, &r) || r.OrderID != s.OrderID || r.ContractVersion != s.ContractVersion || r.ShipmentID != s.ShipmentID || r.BLID != s.BLID || r.EventID != h.EventID || r.EventDataHash != h.DataHash || r.Revision != n || r.Status != h.NewStatus || r.RequestID != h.RequestID || r.TxID != h.TxID {
		return nil, bad
	}
	return &h, nil
}

// 校验运输事件的前序历史记录
func checkShipmentEventPredecessor(s *Shipment, b *BillOfLading, h *ShipmentEvent) error {
	if h.Sequence == 1 {
		return nil
	}
	prev, e := loadShipmentEvent(s, b, h.Sequence-1)
	if e != nil {
		return e
	}
	if prev.NewStatus != h.OldStatus || prev.EventTime > h.EventTime || prev.Timestamp > h.Timestamp || prev.BLRef.Version > h.BLRef.Version || (h.EventType == "REMARK" && prev.Location != h.Location) {
		return errors.New(ErrStateCorrupted)
	}
	return nil
}

// 加载运输业务上下文
func loadOrderShipmentContext(o *TradeOrder, b *BillOfLading) (*Shipment, error) {
	bad := errors.New(ErrStateCorrupted)
	if !validBLFormalMaster(b, o) {
		return nil, bad
	}
	if e := blRequireIndex(KeyOrderBLUnique, o.OrderID, b.BLID); e != nil {
		return nil, e
	}
	id, ok, e := lcIndex(KeyShipmentUniqueOrder, o.OrderID)
	if e != nil {
		return nil, e
	}
	bid, bok, e := lcIndex(KeyShipmentUniqueBL, b.BLID)
	if e != nil {
		return nil, e
	}
	if ok != bok || id != bid {
		return nil, bad
	}
	witnessID, witnessExists, e := lcIndex(KeyShipmentOrderWitness, o.OrderID)
	if e != nil {
		return nil, e
	}
	if witnessExists && (!ok || witnessID != id) {
		return nil, bad
	}
	if ok && witnessExists && witnessID != id {
		return nil, bad
	}
	if !ok {
		if witnessExists {
			return nil, bad
		}
		if b.Status == BLStatusDelivered {
			return nil, bad
		}
		return nil, errors.New(ErrShipmentNotFound)
	}
	var s Shipment
	ok, e = readJSONState(KeyShipment, id, &s)
	if e != nil {
		return nil, e
	}
	if !ok || s.ShipmentID != id || s.OrderID != o.OrderID || s.ContractVersion != o.Version || s.BLID != b.BLID || s.CarrierID != o.CarrierID || s.ImporterID != o.ImporterID || s.Revision < 1 || s.Revision == math.MaxInt64 || s.Revision != s.EventCount || s.CreatedAt < b.IssuedAt || s.UpdatedAt < s.CreatedAt || s.InitialOnBoardAt <= 0 || s.LastEventAt < s.InitialOnBoardAt || s.LastEventAt > s.UpdatedAt || (s.DeliveredAt != 0) != (s.Status == ShipmentDelivered) {
		return nil, bad
	}
	if (s.Status == ShipmentDelivered) != (b.Status == BLStatusDelivered) {
		return nil, bad
	}
	first, e := loadShipmentEvent(&s, b, 1)
	if e != nil {
		return nil, e
	}
	if first.BLRef != s.InitialBLRef || first.EventTime != s.InitialOnBoardAt || first.Timestamp != s.CreatedAt {
		return nil, bad
	}
	last := first
	if s.Revision > 1 {
		last, e = loadShipmentEvent(&s, b, s.Revision)
		if e != nil {
			return nil, e
		}
	}
	if e = checkShipmentEventPredecessor(&s, b, last); e != nil {
		return nil, e
	}
	if last.NewStatus != s.Status || last.EventTime != s.LastEventAt || last.Location != s.LastLocation || last.Timestamp != s.UpdatedAt {
		return nil, bad
	}
	switch s.Status {
	case ShipmentOnBoard:
		if s.DepartedAt != 0 || s.ArrivedAt != 0 {
			return nil, bad
		}
	case ShipmentDeparted, ShipmentInTransit:
		if s.DepartedAt < s.InitialOnBoardAt || s.DepartedAt > s.LastEventAt || s.ArrivedAt != 0 {
			return nil, bad
		}
	case ShipmentArrived, ShipmentDelivered:
		if (s.Status == ShipmentDelivered) != (b.Status == BLStatusDelivered) || (s.Status == ShipmentDelivered && (s.DeliveredAt != s.LastEventAt || s.DeliveredAt != b.DeliveredAt || last.EventType != "DELIVERY")) {
			return nil, bad
		}
		if s.DepartedAt < s.InitialOnBoardAt || s.ArrivedAt < s.DepartedAt || s.ArrivedAt > s.LastEventAt {
			return nil, bad
		}
	default:
		return nil, bad
	}
	current, e := loadBLVersion(b, b.Version)
	if e != nil {
		return nil, e
	}
	if s.DepartedAt > 0 && current.OnBoardDate > s.DepartedAt {
		return nil, bad
	}
	var departure, arrival *ShipmentEvent
	for _, m := range []struct {
		kind string
		at   int64
	}{{"DEPARTURE", s.DepartedAt}, {"ARRIVAL", s.ArrivedAt}} {
		var n int64
		ok, e := readJSONState(KeyShipmentMilestone, id+":"+m.kind, &n)
		if e != nil {
			return nil, e
		}
		if ok != (m.at > 0) {
			return nil, bad
		}
		if ok {
			h, e := loadShipmentEvent(&s, b, n)
			if e != nil {
				return nil, e
			}
			if h.EventType != m.kind || h.EventTime != m.at {
				return nil, bad
			}
			if e = checkShipmentEventPredecessor(&s, b, h); e != nil {
				return nil, e
			}
			if m.kind == "DEPARTURE" {
				departure = h
			} else {
				arrival = h
			}
		}
	}
	if arrival != nil && (departure == nil || departure.Sequence >= arrival.Sequence || departure.Timestamp > arrival.Timestamp || departure.BLRef.Version > arrival.BLRef.Version) {
		return nil, bad
	}
	if e = auditShipmentHistory(&s, b); e != nil {
		return nil, e
	}
	return &s, nil
}
func validateBLAmendmentAgainstTradeFacts(o *TradeOrder, b *BillOfLading, t BLTransportInput) error {
	if e := ensureTradeContentUnlocked(o); e != nil {
		return e
	}
	s, e := loadOrderShipmentContext(o, b)
	if e != nil {
		if e.Error() == ErrShipmentNotFound {
			return blAbsent(KeyInspectionPassed, versionField(o.OrderID, o.Version), ErrStateCorrupted)
		}
		return e
	}
	if s.DepartedAt > 0 && t.OnBoardDate > s.DepartedAt {
		return errors.New(ErrBLShipmentFactConflict)
	}
	return validateBLInspectionFacts(o, b, s, t)
}
