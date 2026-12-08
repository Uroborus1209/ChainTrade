package orderinput

import (
	"encoding/json"
	"strings"
	"unicode"
)

// 构建提单业务请求
func BuildBL(method, order, bl, amend string, raw []byte, resolve Resolver) (string, []byte, error) {
	if isFlow(method) {
		return BuildBLFlow(method, order, bl, amend, raw)
	}
	keys := []string{"request_id"}
	nums := []string{}
	transport, why, required := false, false, false
	switch method {
	case "CreateBLDraft":
		keys = append(keys, "bl_id")
		nums = append(nums, "contract_version")
		transport = true
	case "UpdateBLDraft":
		nums = append(nums, "expected_revision")
		transport = true
	case "WithdrawBLDraft", "ObjectBL":
		nums = append(nums, "expected_revision")
		why = true
		required = true
	case "AcceptBL":
		nums = append(nums, "expected_revision")
		why = true
	case "IssueBL":
		keys = append(keys, "document_id")
		nums = append(nums, "expected_revision", "expected_order_revision", "expected_lc_revision")
	case "ProposeBLAmendment":
		keys = append(keys, "amendment_id")
		nums = append(nums, "expected_revision")
		transport = true
		why = true
		required = true
	case "ApproveBLAmendment", "RejectBLAmendment":
		nums = append(nums, "expected_revision", "expected_application_revision")
		why = true
		required = method == "RejectBLAmendment"
	default:
		return "", nil, ErrInvalid
	}
	limits := map[string]int{"vessel_name": 128, "voyage_no": 64, "port_of_loading": 128, "port_of_discharge": 128, "place_of_issue": 128, "package_type": 64, "shipping_marks": 512, "freight_term": 16, "remarks": 2048}
	if transport {
		for k := range limits {
			keys = append(keys, k)
		}
		nums = append(nums, "on_board_date", "package_count", "gross_weight_gram", "measurement_cm3")
		keys = append(keys, "container_numbers", "seal_numbers", "upload_id")
	}
	keys = append(keys, nums...)
	if why {
		keys = append(keys, "reason")
	}
	m, e := object(raw, keys)
	if e != nil {
		return "", nil, e
	}
	req := getString(m, "request_id")
	if method == "CreateBLDraft" {
		bl = getString(m, "bl_id")
	}
	if method == "ProposeBLAmendment" {
		amend = getString(m, "amendment_id")
	}
	if !id.MatchString(order) || !id.MatchString(bl) || !id.MatchString(req) {
		return "", nil, ErrInvalid
	}
	out := map[string]any{"request_id": req, "order_id": order, "bl_id": bl}
	if strings.Contains(method, "BLAmendment") {
		if !id.MatchString(amend) {
			return "", nil, ErrInvalid
		}
		out["amendment_id"] = amend
	}
	if method == "IssueBL" {
		d := getString(m, "document_id")
		if !id.MatchString(d) {
			return "", nil, ErrInvalid
		}
		out["document_id"] = d
	}
	for _, k := range nums {
		var n int64
		if json.Unmarshal(m[k], &n) != nil || n < 0 || (n == 0 && k != "measurement_cm3") {
			return "", nil, ErrInvalid
		}
		out[k] = n
	}
	if why {
		if !reason(m, "reason", required) {
			return "", nil, ErrInvalid
		}
		out["reason"] = getString(m, "reason")
	}
	if transport {
		for k, max := range limits {
			var v string
			optional := k == "shipping_marks" || k == "remarks"
			if m[k] != nil && json.Unmarshal(m[k], &v) != nil {
				return "", nil, ErrInvalid
			}
			v = strings.TrimSpace(v)
			if len(v) > max || !text(v, max, !optional) {
				return "", nil, ErrInvalid
			}
			out[k] = v
		}
		if out["freight_term"] != "PREPAID" && out["freight_term"] != "COLLECT" {
			return "", nil, ErrInvalid
		}
		lists := map[string][]string{}
		for _, k := range []string{"container_numbers", "seal_numbers"} {
			var vs []string
			if m[k] != nil && json.Unmarshal(m[k], &vs) != nil {
				return "", nil, ErrInvalid
			}
			if len(vs) > 100 {
				return "", nil, ErrInvalid
			}
			seen := map[string]bool{}
			for i, v := range vs {
				v = strings.TrimSpace(v)
				if len(v) > 64 || !text(v, 64, true) || seen[v] {
					return "", nil, ErrInvalid
				}
				vs[i] = v
				seen[v] = true
			}
			if len(vs) == 0 {
				vs = nil
			}
			lists[k] = vs
			out[k] = vs
		}
		if len(lists["seal_numbers"]) > 0 && len(lists["seal_numbers"]) != len(lists["container_numbers"]) {
			return "", nil, ErrInvalid
		}
		u := getString(m, "upload_id")
		if !uploadID.MatchString(u) || resolve == nil {
			return "", nil, ErrInvalid
		}
		f, e := resolve(u)
		if e != nil {
			return "", nil, e
		}
		if !hash.MatchString(f.Hash) || f.URI != "bills_of_lading/"+f.Hash+".pdf" || !text(f.Name, 256, true) || strings.ContainsAny(f.Name, "/\\") || !strings.HasSuffix(strings.ToLower(f.Name), ".pdf") || strings.ContainsFunc(f.Name, unicode.IsControl) {
			return "", nil, ErrInvalid
		}
		out["file_hash"], out["file_name"], out["file_uri"] = f.Hash, f.Name, f.URI
	}
	b, e := json.Marshal(out)
	return req, b, e
}
