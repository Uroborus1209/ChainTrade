package orderinput

import (
	"encoding/json"
	"math"
)

// 构建交付业务请求
func BuildDelivery(order string, raw []byte, resolve func(string) (PDF, error)) (string, []byte, error) {
	ids := []string{"request_id", "delivery_id", "event_id", "shipment_id", "bl_id", "release_id"}
	nums := []string{"expected_shipment_revision", "expected_bl_revision", "expected_order_revision", "delivery_time"}
	keys := append(append(append([]string{}, ids...), nums...), "delivery_place", "remarks", "upload_id")
	m, e := object(raw, keys)
	if e != nil || !id.MatchString(order) {
		return "", nil, ErrInvalid
	}
	out := map[string]any{"order_id": order}
	for _, k := range ids {
		v := getString(m, k)
		if !id.MatchString(v) {
			return "", nil, ErrInvalid
		}
		out[k] = v
	}
	for _, k := range nums {
		var v int64
		if json.Unmarshal(m[k], &v) != nil || v < 1 || v == math.MaxInt64 {
			return "", nil, ErrInvalid
		}
		out[k] = v
	}
	place := getString(m, "delivery_place")
	var remarks string
	if !text(place, 256, true) || len(m["remarks"]) > 0 && json.Unmarshal(m["remarks"], &remarks) != nil || !text(remarks, 4096, false) {
		return "", nil, ErrInvalid
	}
	uid := getString(m, "upload_id")
	if !uploadID.MatchString(uid) || resolve == nil {
		return "", nil, ErrInvalid
	}
	f, e := resolve(uid)
	if e != nil {
		return "", nil, e
	}
	if !hash.MatchString(f.Hash) || f.URI != "delivery_receipts/"+f.Hash+".pdf" || f.Name == "" {
		return "", nil, ErrInvalid
	}
	out["delivery_place"], out["remarks"] = place, remarks
	out["file_hash"], out["file_name"], out["file_uri"] = f.Hash, f.Name, f.URI
	b, e := json.Marshal(out)
	return getString(m, "request_id"), b, e
}
