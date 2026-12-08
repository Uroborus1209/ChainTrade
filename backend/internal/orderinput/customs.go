package orderinput

import (
	"encoding/json"
	"math"
	"strings"
)

// 构建海关业务请求
func BuildCustoms(method, order, entity string, raw []byte, resolve Resolver) (string, []byte, error) {
	keys := []string{"request_id"}
	ids := []string{}
	nums := map[string]int64{}
	texts := map[string]int{}
	reason, required, file := false, false, false
	switch method {
	case "CreateCustomsApplication":
		ids = []string{"application_id", "declaration_id", "customs_id"}
		nums["contract_version"] = 1
		nums["base_version"] = 0
		nums["bl_version"] = 1
		reason = true
		file = true
	case "UpdateCustomsApplicationDraft":
		nums["expected_revision"] = 1
		nums["bl_version"] = 1
		file = true
	case "SubmitCustomsApplication":
		nums["expected_revision"] = 1
		nums["expected_bl_revision"] = 1
	case "WithdrawCustomsApplication", "RejectCustomsApplication":
		nums["expected_revision"] = 1
		reason = true
		required = true
	case "ApproveCustomsApplication":
		ids = []string{"document_id"}
		nums["expected_revision"] = 1
		nums["expected_bl_revision"] = 1
		nums["expected_customs_revision"] = 0
		reason = true
	case "ReleaseCustoms":
		ids = []string{"release_id"}
		for _, k := range []string{"expected_order_revision", "expected_shipment_revision", "expected_bl_revision", "expected_origin_revision", "expected_customs_revision"} {
			nums[k] = 1
		}
		texts["release_place"] = 256
		reason = true
	default:
		return "", nil, ErrInvalid
	}
	if file {
		texts["origin_country"] = 256
		texts["declaration_place"] = 256
		keys = append(keys, "declaration_remarks", "hs_code", "upload_id")
	}
	if reason {
		keys = append(keys, "reason")
	}
	keys = append(keys, ids...)
	for k := range nums {
		keys = append(keys, k)
	}
	for k := range texts {
		keys = append(keys, k)
	}
	m, e := object(raw, keys)
	if e != nil {
		return "", nil, e
	}
	req := getString(m, "request_id")
	if !id.MatchString(order) || !id.MatchString(req) {
		return "", nil, ErrInvalid
	}
	out := map[string]any{"order_id": order, "request_id": req}
	if method != "CreateCustomsApplication" {
		if !id.MatchString(entity) {
			return "", nil, ErrInvalid
		}
		k := "application_id"
		if method == "ReleaseCustoms" {
			k = "declaration_id"
		}
		out[k] = entity
	}
	for _, k := range ids {
		v := getString(m, k)
		if !id.MatchString(v) {
			return "", nil, ErrInvalid
		}
		out[k] = v
	}
	for k, min := range nums {
		var v int64
		if json.Unmarshal(m[k], &v) != nil || v < min || strings.HasPrefix(k, "expected_") && v == math.MaxInt64 {
			return "", nil, ErrInvalid
		}
		out[k] = v
	}
	for k, max := range texts {
		v := getString(m, k)
		if !text(v, max, true) {
			return "", nil, ErrInvalid
		}
		out[k] = v
	}
	if reason {
		var v string
		if len(m["reason"]) > 0 && json.Unmarshal(m["reason"], &v) != nil || !text(v, 1024, required) {
			return "", nil, ErrInvalid
		}
		out["reason"] = v
	}
	if file {
		hs := getString(m, "hs_code")
		if len(hs) < 6 || len(hs) > 10 || strings.Trim(hs, "0123456789") != "" {
			return "", nil, ErrInvalid
		}
		out["hs_code"] = hs
		var remarks string
		if len(m["declaration_remarks"]) > 0 && json.Unmarshal(m["declaration_remarks"], &remarks) != nil || !text(remarks, 4096, false) {
			return "", nil, ErrInvalid
		}
		out["declaration_remarks"] = remarks
		uid := getString(m, "upload_id")
		if !uploadID.MatchString(uid) || resolve == nil {
			return "", nil, ErrInvalid
		}
		f, e := resolve(uid)
		if e != nil {
			return "", nil, e
		}
		if !hash.MatchString(f.Hash) || f.URI != "customs_declarations/"+f.Hash+".pdf" || f.Name == "" {
			return "", nil, ErrInvalid
		}
		out["file_hash"] = f.Hash
		out["file_name"] = f.Name
		out["file_uri"] = f.URI
	}
	b, e := json.Marshal(out)
	return req, b, e
}
