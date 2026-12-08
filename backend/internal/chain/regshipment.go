package chain

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
)

var grantMethods = map[string]bool{"GrantBLRegulatoryAccess": true, "RevokeBLRegulatoryAccess": true, "GrantTradeRegulatoryAccess": true, "RevokeTradeRegulatoryAccess": true}
var shipmentMethods = map[string]string{"CreateShipment": "CREATE_SHIPMENT", "RecordDeparture": "DEPARTURE", "RecordTransitEvent": "TRANSIT", "RecordArrival": "ARRIVAL", "RecordShipmentRemark": "REMARK"}

func IsGrantMethod(m string) bool    { return grantMethods[m] }
func IsShipmentMethod(m string) bool { return shipmentMethods[m] != "" }
func AllowedRegShipmentMethod(role, m string) bool {
	return role == "admin" && IsGrantMethod(m) || role == "carrier" && IsShipmentMethod(m)
}
func ScopeRole(s string) string {
	switch s {
	case "CARGO_INSPECTION", "ORIGIN_CERTIFICATION":
		return "INSPECTOR"
	case "CUSTOMS_REVIEW", "CUSTOMS_RELEASE":
		return "CUSTOMS"
	}
	return ""
}

type RegShipmentQuery struct {
	OrderID       string `json:"order_id"`
	IdentityID    string `json:"identity_id,omitempty"`
	Scope         string `json:"scope,omitempty"`
	ShipmentID    string `json:"shipment_id,omitempty"`
	EventID       string `json:"event_id,omitempty"`
	Sequence      int64  `json:"sequence,omitempty"`
	StartSequence int64  `json:"start_sequence,omitempty"`
	StartRevision int64  `json:"start_revision,omitempty"`
	Limit         int64  `json:"limit,omitempty"`
	Cursor        string `json:"cursor,omitempty"`
	FileHash      string `json:"file_hash,omitempty"`
}

func RegShipmentReader(role, method string) bool {
	reg := role == "customs" || role == "inspector"
	switch method {
	case "GetBLRegulatoryAccess", "GetTradeRegulatoryAccess", "GetTradeRegulatoryHistory":
		return reg || role == "admin"
	case "ListTradeRegulatoryAccess":
		return role == "admin"
	case "GetBLRegulatorySummary":
		return reg
	case "GetShipment", "GetShipmentByOrder":
		return reg || BLReader(role)
	case "GetShipmentEvent", "ListShipmentEvents", "VerifyShipmentEvidenceHash":
		return BLReader(role)
	}
	return false
}
func (m *Manager) RegShipmentRead(ctx context.Context, role, method string, q RegShipmentQuery) (json.RawMessage, error) {
	if !RegShipmentReader(role, method) || !validID(q.OrderID) || q.Limit < 0 || q.Limit > 100 || q.StartSequence < 0 || q.StartRevision < 0 || q.Sequence < 0 {
		return nil, ErrProtocol
	}
	for _, s := range []string{q.IdentityID, q.ShipmentID, q.EventID} {
		if s != "" && !validID(s) {
			return nil, ErrProtocol
		}
	}
	if q.Scope != "" && ScopeRole(q.Scope) == "" {
		return nil, ErrProtocol
	}
	if q.Cursor != "" {
		p := strings.Split(q.Cursor, ":")
		if len(p) != 2 || !validID(p[0]) || ScopeRole(p[1]) == "" {
			return nil, ErrProtocol
		}
	}
	if q.FileHash != "" && !txPattern.MatchString(q.FileHash) {
		return nil, ErrProtocol
	}
	return m.orderRead(ctx, role, method, q)
}

type GrantRecord struct {
	OrderID       string `json:"order_id"`
	IdentityID    string `json:"identity_id"`
	Role          string `json:"role"`
	Scope         string `json:"scope,omitempty"`
	Status        string `json:"status"`
	Revision      int64  `json:"revision"`
	GrantedBy     string `json:"granted_by"`
	GrantedAt     int64  `json:"granted_at"`
	RevokedBy     string `json:"revoked_by"`
	RevokedAt     int64  `json:"revoked_at"`
	RevokedReason string `json:"revoked_reason"`
	UpdatedAt     int64  `json:"updated_at"`
}
type GrantResult struct {
	GrantRecord
	RequestID string `json:"request_id"`
	TxID      string `json:"tx_id"`
}
type grantHistory struct {
	GrantResult
	Action string `json:"action"`
	Reason string `json:"reason"`
}
type grantRequest struct {
	IdentityID string `json:"identity_id"`
	Scope      string `json:"scope"`
	Revision   int64  `json:"expected_revision"`
	Reason     string `json:"reason"`
}

func checkGrant(c Command, tx, actor string, raw []byte, query func(string, any) (json.RawMessage, error)) error {
	var p grantRequest
	var r GrantResult
	if json.Unmarshal(c.Payload, &p) != nil || json.Unmarshal(raw, &r) != nil || r.OrderID != c.BusinessID || r.IdentityID != p.IdentityID || r.Scope != p.Scope || r.TxID != tx || r.RequestID != c.RequestID || r.Revision < 1 || p.Revision != r.Revision-1 || r.GrantedBy != actor || r.GrantedAt <= 0 || r.UpdatedAt < r.GrantedAt {
		return ErrUnconfirmed
	}
	revoke := strings.HasPrefix(c.Method, "Revoke")
	if revoke {
		if r.Status != "REVOKED" || r.Revision%2 != 0 || r.RevokedBy != actor || r.RevokedAt != r.UpdatedAt || r.RevokedReason != p.Reason {
			return ErrUnconfirmed
		}
	} else if r.Status != "ACTIVE" || r.Revision%2 != 1 || r.UpdatedAt != r.GrantedAt || r.RevokedAt != 0 || r.RevokedBy != "" || r.RevokedReason != "" {
		return ErrUnconfirmed
	}
	q := RegShipmentQuery{OrderID: c.BusinessID, IdentityID: p.IdentityID, Scope: p.Scope}
	if strings.Contains(c.Method, "TradeRegulatory") {
		if ScopeRole(p.Scope) != r.Role {
			return ErrUnconfirmed
		}
		q.StartRevision = r.Revision
		q.Limit = 1
		h, e := query("GetTradeRegulatoryHistory", q)
		var page struct {
			Items []grantHistory `json:"items"`
		}
		if e != nil || json.Unmarshal(h, &page) != nil || len(page.Items) != 1 || page.Items[0].GrantResult != r || page.Items[0].Action != c.Method || page.Items[0].Reason != p.Reason {
			return ErrUnconfirmed
		}
		return nil
	}
	if p.Scope != "" || (r.Role != "CUSTOMS" && r.Role != "INSPECTOR") {
		return ErrUnconfirmed
	}
	h, e := query("GetBLRegulatoryAccess", q)
	var current GrantRecord
	if e != nil || json.Unmarshal(h, &current) != nil || current != r.GrantRecord {
		return ErrUnconfirmed
	}
	return nil
}

type ShipmentRef struct {
	ID       string `json:"id"`
	Version  int64  `json:"version"`
	DataHash string `json:"data_hash"`
}
type ShipmentEvent struct {
	ShipmentID   string        `json:"shipment_id"`
	EventID      string        `json:"event_id"`
	OrderID      string        `json:"order_id"`
	Sequence     int64         `json:"sequence"`
	Revision     int64         `json:"revision"`
	EventType    string        `json:"event_type"`
	OldStatus    string        `json:"old_status"`
	NewStatus    string        `json:"new_status"`
	EventTime    int64         `json:"event_time"`
	Location     string        `json:"location"`
	Description  string        `json:"description"`
	BLRef        ShipmentRef   `json:"bl_ref"`
	Evidence     *DocumentFile `json:"evidence,omitempty"`
	OperatorID   string        `json:"operator_id"`
	OperatorRole string        `json:"operator_role"`
	RequestID    string        `json:"request_id"`
	TxID         string        `json:"tx_id"`
	Timestamp    int64         `json:"timestamp"`
	DataHash     string        `json:"data_hash"`
}
type ShipmentResult struct {
	OrderID          string `json:"order_id"`
	ContractVersion  int64  `json:"contract_version"`
	EntityType       string `json:"entity_type"`
	EntityID         string `json:"entity_id"`
	Status           string `json:"status"`
	Version          int64  `json:"version"`
	Revision         int64  `json:"revision"`
	EventID          string `json:"event_id"`
	EventDataHash    string `json:"event_data_hash"`
	BLID             string `json:"bl_id"`
	ShipmentID       string `json:"shipment_id"`
	ShipmentStatus   string `json:"shipment_status"`
	ShipmentRevision int64  `json:"shipment_revision"`
	RequestID        string `json:"request_id"`
	TxID             string `json:"tx_id"`
}
type shipmentRequest struct {
	ShipmentID  string        `json:"shipment_id"`
	EventID     string        `json:"event_id"`
	BLID        string        `json:"bl_id"`
	Revision    int64         `json:"expected_revision"`
	EventTime   int64         `json:"event_time"`
	Location    string        `json:"location"`
	Description string        `json:"description"`
	Evidence    *DocumentFile `json:"evidence"`
}

func ShipmentEventHash(h ShipmentEvent) string {
	h.DataHash = ""
	b, e := json.Marshal(h)
	if e != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
func checkShipment(c Command, tx, actor string, raw []byte, query func(string, any) (json.RawMessage, error)) error {
	var r ShipmentResult
	var p shipmentRequest
	if json.Unmarshal(raw, &r) != nil || json.Unmarshal(c.Payload, &p) != nil || r.OrderID != c.BusinessID || r.RequestID != c.RequestID || r.TxID != tx || r.EntityType != "SHIPMENT" || r.EntityID != p.ShipmentID || r.ShipmentID != p.ShipmentID || r.EventID != p.EventID || r.Revision < 1 || r.Revision-1 != p.Revision || r.ShipmentRevision != r.Revision || r.ContractVersion < 1 || r.Version != 0 || r.Status != r.ShipmentStatus || !validID(r.BLID) || !txPattern.MatchString(r.EventDataHash) {
		return ErrUnconfirmed
	}
	v, e := query("GetShipmentEvent", RegShipmentQuery{OrderID: r.OrderID, ShipmentID: r.ShipmentID, EventID: r.EventID})
	var h ShipmentEvent
	if e != nil || json.Unmarshal(v, &h) != nil || h.OrderID != r.OrderID || h.ShipmentID != r.ShipmentID || h.EventID != r.EventID || h.Sequence != r.Revision || h.Revision != r.Revision || h.EventType != shipmentMethods[c.Method] || h.NewStatus != r.Status || h.OperatorID != actor || h.OperatorRole != "CARRIER" || h.RequestID != c.RequestID || h.TxID != tx || h.Timestamp <= 0 || h.EventTime <= 0 || h.EventTime > h.Timestamp || h.BLRef.ID != r.BLID || h.BLRef.Version < 1 || !txPattern.MatchString(h.BLRef.DataHash) || h.DataHash != r.EventDataHash || ShipmentEventHash(h) != h.DataHash {
		return ErrUnconfirmed
	}
	if c.Method == "CreateShipment" {
		if h.NewStatus != "ON_BOARD" || h.OldStatus != "" || p.BLID != r.BLID || h.Evidence != nil {
			return ErrUnconfirmed
		}
	} else {
		if h.EventTime != p.EventTime || h.Description != p.Description || c.Method != "RecordShipmentRemark" && h.Location != strings.TrimSpace(p.Location) || (h.Evidence == nil) != (p.Evidence == nil) || h.Evidence != nil && *h.Evidence != *p.Evidence {
			return ErrUnconfirmed
		}
		switch c.Method {
		case "RecordDeparture":
			if h.OldStatus != "ON_BOARD" || h.NewStatus != "DEPARTED" {
				return ErrUnconfirmed
			}
		case "RecordTransitEvent":
			if (h.OldStatus != "DEPARTED" && h.OldStatus != "IN_TRANSIT") || h.NewStatus != "IN_TRANSIT" {
				return ErrUnconfirmed
			}
		case "RecordArrival":
			if (h.OldStatus != "DEPARTED" && h.OldStatus != "IN_TRANSIT") || h.NewStatus != "ARRIVED" {
				return ErrUnconfirmed
			}
		case "RecordShipmentRemark":
			if h.OldStatus != h.NewStatus {
				return ErrUnconfirmed
			}
		}
	}
	return nil
}
func (g *Transactions) verifyRegShipment(ctx context.Context, role, tx string, c Command) (Evidence, error) {
	var out Evidence
	if !txPattern.MatchString(tx) || !c.Valid(role) {
		return out, ErrProtocol
	}
	_, e := g.manager.use(ctx, role, func(t Transport, a Caller) (json.RawMessage, error) {
		x, ok := t.(ledgerTransport)
		if !ok {
			return nil, ErrTransport
		}
		rec, err := x.committedOrder(c.Method, tx, c.Payload, a.Org)
		if err != nil || rec.TxID != tx || !rec.HasContract {
			return nil, ErrUnconfirmed
		}
		if rec.Code != 0 || rec.ContractCode != 0 {
			if !errorCode.Match(rec.Result) || len(rec.Result) > 128 {
				return nil, ErrUnconfirmed
			}
			out = Evidence{TxID: tx, Outcome: "REJECTED", ErrorCode: string(rec.Result)}
			return nil, nil
		}
		q := func(method string, v any) (json.RawMessage, error) {
			p, _ := json.Marshal(v)
			return run(t, method, map[string][]byte{"data": p})
		}
		if IsGrantMethod(c.Method) {
			err = checkGrant(c, tx, a.Identity.ID, rec.Result, q)
		} else {
			err = checkShipment(c, tx, a.Identity.ID, rec.Result, q)
		}
		if err != nil {
			return nil, err
		}
		out = Evidence{TxID: tx, Outcome: "SUCCESS", Result: bytes.Clone(rec.Result)}
		return nil, nil
	})
	return out, e
}
