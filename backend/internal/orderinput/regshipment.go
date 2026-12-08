package orderinput

import (
	"encoding/json"
	"math"
	"strings"
)

func BuildGrant(method, order, identity, scope string, raw []byte) (string, []byte, error) {
	trade := strings.Contains(method, "TradeRegulatory")
	revoke := strings.HasPrefix(method, "Revoke")
	switch method {
	case "GrantBLRegulatoryAccess", "RevokeBLRegulatoryAccess", "GrantTradeRegulatoryAccess", "RevokeTradeRegulatoryAccess":
	default:
		return "", nil, ErrInvalid
	}
	keys := []string{"request_id", "expected_revision", "reason"}
	if !revoke {
		keys = append(keys, "identity_id")
		if trade {
			keys = append(keys, "scope")
		}
	}
	m, e := object(raw, keys)
	if e != nil {
		return "", nil, e
	}
	if !revoke {
		identity = getString(m, "identity_id")
		scope = getString(m, "scope")
	}
	req := getString(m, "request_id")
	var rev int64
	if json.Unmarshal(m["expected_revision"], &rev) != nil || rev < 0 || rev == math.MaxInt64 || revoke && rev < 1 || !id.MatchString(order) || !id.MatchString(identity) || !id.MatchString(req) || !reason(m, "reason", revoke) {
		return "", nil, ErrInvalid
	}
	out := map[string]any{"order_id": order, "identity_id": identity, "request_id": req, "expected_revision": rev, "reason": getString(m, "reason")}
	if trade {
		switch scope {
		case "CARGO_INSPECTION", "ORIGIN_CERTIFICATION", "CUSTOMS_REVIEW", "CUSTOMS_RELEASE":
		default:
			return "", nil, ErrInvalid
		}
		out["scope"] = scope
	}
	b, e := json.Marshal(out)
	return req, b, e
}
func BuildShipment(method, order, sid string, raw []byte, resolve func(string) (PDF, error)) (string, []byte, error) {
	create := method == "CreateShipment"
	remark := method == "RecordShipmentRemark"
	keys := []string{"request_id", "event_id"}
	switch method {
	case "CreateShipment", "RecordDeparture", "RecordTransitEvent", "RecordArrival", "RecordShipmentRemark":
	default:
		return "", nil, ErrInvalid
	}
	if create {
		keys = append(keys, "shipment_id", "bl_id", "expected_bl_revision")
	} else {
		keys = append(keys, "expected_revision", "event_time", "description", "upload_id")
		if !remark {
			keys = append(keys, "location", "expected_bl_revision")
		}
	}
	m, e := object(raw, keys)
	if e != nil {
		return "", nil, e
	}
	if create {
		sid = getString(m, "shipment_id")
	}
	req, eid := getString(m, "request_id"), getString(m, "event_id")
	if !id.MatchString(order) || !id.MatchString(sid) || !id.MatchString(req) || !id.MatchString(eid) {
		return "", nil, ErrInvalid
	}
	out := map[string]any{"order_id": order, "shipment_id": sid, "request_id": req, "event_id": eid}
	if !remark {
		n := integer(m, "expected_bl_revision")
		if n < 1 {
			return "", nil, ErrInvalid
		}
		out["expected_bl_revision"] = n
	}
	if create {
		bl := getString(m, "bl_id")
		if !id.MatchString(bl) {
			return "", nil, ErrInvalid
		}
		out["bl_id"] = bl
	} else {
		n, t := integer(m, "expected_revision"), integer(m, "event_time")
		if n < 1 || n >= math.MaxInt64-1 || t < 1 {
			return "", nil, ErrInvalid
		}
		out["expected_revision"] = n
		out["event_time"] = t
		var desc string
		if v := m["description"]; len(v) > 0 && json.Unmarshal(v, &desc) != nil {
			return "", nil, ErrInvalid
		}
		if !text(desc, 4096, remark) {
			return "", nil, ErrInvalid
		}
		out["description"] = desc
		if !remark {
			loc := getString(m, "location")
			if !text(loc, 256, true) {
				return "", nil, ErrInvalid
			}
			out["location"] = strings.TrimSpace(loc)
		}
		if v := m["upload_id"]; len(v) > 0 {
			uid := getString(m, "upload_id")
			if !uploadID.MatchString(uid) || resolve == nil {
				return "", nil, ErrInvalid
			}
			f, e := resolve(uid)
			if e != nil {
				return "", nil, e
			}
			out["evidence"] = map[string]string{"file_hash": f.Hash, "file_name": f.Name, "file_uri": f.URI}
		}
	}
	b, e := json.Marshal(out)
	return req, b, e
}
