package orderinput

import (
	"encoding/json"
	"math"
)

// 构建检验及原产地业务请求
func BuildInspectionOrigin(method, order, entity string, raw []byte, resolve Resolver) (string, []byte, error) {
	keys := []string{"request_id"}
	ids := []string{}
	texts := map[string]int{}
	nums := map[string]int64{}
	reasonRequired := false
	file := false
	create := false
	inspection := false
	switch method {
	case "RequestInspection":
		create = true
		inspection = true
		ids = []string{"inspection_id", "shipment_id", "inspector_id"}
		nums["expected_shipment_revision"] = 1
		keys = append(keys, "reason")
	case "WithdrawInspection":
		inspection = true
		reasonRequired = true
		keys = append(keys, "reason")
	case "ApproveInspection", "RejectInspection":
		inspection = true
		ids = []string{"report_id"}
		nums["expected_bl_revision"] = 1
		nums["inspection_time"] = 1
		nums["inspected_quantity"] = 0
		texts["inspection_place"] = 256
		keys = append(keys, "findings")
		file = true
	case "CreateOriginApplication":
		create = true
		ids = []string{"application_id", "origin_id", "inspector_id"}
		nums["contract_version"] = 1
		nums["base_version"] = 0
		keys = append(keys, "reason", "origin_statement")
		texts["origin_country"] = 256
		texts["origin_criterion"] = 1024
	case "UpdateOriginApplicationDraft":
		texts["origin_country"] = 256
		texts["origin_criterion"] = 1024
		keys = append(keys, "origin_statement")
	case "SubmitOriginApplication":
	case "WithdrawOriginApplication", "RejectOriginApplication":
		reasonRequired = true
		keys = append(keys, "reason")
	case "ApproveOriginApplication":
		ids = []string{"document_id"}
		nums["expected_origin_revision"] = 0
		keys = append(keys, "reason")
		file = true
	default:
		return "", nil, ErrInvalid
	}
	if !create {
		nums["expected_revision"] = 1
	}
	for _, k := range ids {
		keys = append(keys, k)
	}
	for k := range texts {
		keys = append(keys, k)
	}
	for k := range nums {
		keys = append(keys, k)
	}
	if file {
		keys = append(keys, "upload_id")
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
	for _, k := range ids {
		v := getString(m, k)
		if !id.MatchString(v) {
			return "", nil, ErrInvalid
		}
		out[k] = v
	}
	if !create {
		if !id.MatchString(entity) {
			return "", nil, ErrInvalid
		}
		k := "application_id"
		if inspection {
			k = "inspection_id"
		}
		out[k] = entity
	}
	for k, min := range nums {
		var v int64
		if json.Unmarshal(m[k], &v) != nil || v < min || (k == "expected_revision" && v == math.MaxInt64) {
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
	for _, k := range keys {
		switch k {
		case "reason", "findings", "origin_statement":
			required := k == "reason" && reasonRequired || k == "findings" && method == "RejectInspection"
			max := 1024
			if k == "origin_statement" {
				max = 4096
			}
			var v string
			if len(m[k]) > 0 && json.Unmarshal(m[k], &v) != nil || !text(v, max, required) {
				return "", nil, ErrInvalid
			}
			out[k] = v
		}
	}
	if file {
		uid := getString(m, "upload_id")
		if !uploadID.MatchString(uid) || resolve == nil {
			return "", nil, ErrInvalid
		}
		f, e := resolve(uid)
		if e != nil {
			return "", nil, e
		}
		out["file_hash"] = f.Hash
		out["file_name"] = f.Name
		out["file_uri"] = f.URI
	}
	b, e := json.Marshal(out)
	return req, b, e
}
