package orderinput

import (
	"encoding/json"
	"math"
	"sort"
)

// 构建交单业务请求
func BuildPresentation(method, order, entity string, raw []byte, resolve Resolver) (string, []byte, error) {
	keys := []string{"request_id", "contract_version"}
	create := method == "CreateLCPresentation"
	draft := create || method == "UpdateLCPresentationDraft"
	basis := method == "SubmitLCPresentation" || method == "ApproveLCPresentation"
	review := method == "WithdrawLCPresentation" || method == "RejectLCPresentation" || method == "ApproveLCPresentation"
	if !draft && !basis && !review {
		return "", nil, ErrInvalid
	}
	if create {
		keys = append(keys, "presentation_id")
	} else {
		keys = append(keys, "expected_revision")
	}
	if draft {
		keys = append(keys, "lc_id", "lc_version", "bl_id", "bl_version", "documents", "invoice", "remarks")
	}
	if basis {
		keys = append(keys, "expected_order_revision", "expected_lc_revision", "expected_bl_revision")
	}
	if review {
		keys = append(keys, "reason")
	}
	if method == "ApproveLCPresentation" {
		keys = append(keys, "settlement_id")
	}
	m, e := object(raw, keys)
	if e != nil {
		return "", nil, e
	}
	req := getString(m, "request_id")
	if create {
		entity = getString(m, "presentation_id")
	}
	if !id.MatchString(req) || !id.MatchString(order) || !id.MatchString(entity) {
		return "", nil, ErrInvalid
	}
	out := map[string]any{"request_id": req, "order_id": order, "presentation_id": entity}
	nums := []string{"contract_version"}
	if !create {
		nums = append(nums, "expected_revision")
	}
	if draft {
		nums = append(nums, "lc_version", "bl_version")
	}
	if basis {
		nums = append(nums, "expected_order_revision", "expected_lc_revision", "expected_bl_revision")
	}
	for _, k := range nums {
		var n int64
		if json.Unmarshal(m[k], &n) != nil || n < 1 || n == math.MaxInt64 {
			return "", nil, ErrInvalid
		}
		out[k] = n
	}
	if review {
		if !reason(m, "reason", method == "RejectLCPresentation") {
			return "", nil, ErrInvalid
		}
		out["reason"] = getString(m, "reason")
	}
	if method == "ApproveLCPresentation" {
		v := getString(m, "settlement_id")
		if !id.MatchString(v) {
			return "", nil, ErrInvalid
		}
		out["settlement_id"] = v
	}
	if draft {
		for _, k := range []string{"lc_id", "bl_id"} {
			v := getString(m, k)
			if !id.MatchString(v) {
				return "", nil, ErrInvalid
			}
			out[k] = v
		}
		if !reason(m, "remarks", false) {
			return "", nil, ErrInvalid
		}
		out["remarks"] = getString(m, "remarks")
		var list []json.RawMessage
		if json.Unmarshal(m["documents"], &list) != nil || list == nil || len(list) > 4 {
			return "", nil, ErrInvalid
		}
		docs := make([]map[string]any, 0, len(list))
		seen := map[string]bool{}
		for _, d := range list {
			v, e := object(d, []string{"document_type", "document_id", "document_version"})
			if e != nil {
				return "", nil, e
			}
			typ, di := getString(v, "document_type"), getString(v, "document_id")
			switch typ {
			case "TRADE_CONTRACT", "BILL_OF_LADING", "CERTIFICATE_OF_ORIGIN", "CUSTOMS_DECLARATION":
			default:
				return "", nil, ErrInvalid
			}
			n := integer(v, "document_version")
			if n < 1 || !id.MatchString(di) || seen[typ] {
				return "", nil, ErrInvalid
			}
			seen[typ] = true
			docs = append(docs, map[string]any{"document_type": typ, "document_id": di, "document_version": n})
		}
		sort.Slice(docs, func(i, j int) bool { return docs[i]["document_type"].(string) < docs[j]["document_type"].(string) })
		out["documents"] = docs
		if len(m["invoice"]) > 0 {
			v, e := object(m["invoice"], []string{"invoice_no", "issue_date", "upload_id"})
			if e != nil {
				return "", nil, e
			}
			no, uid := getString(v, "invoice_no"), getString(v, "upload_id")
			date := integer(v, "issue_date")
			if !text(no, 256, true) || date <= 0 || !uploadID.MatchString(uid) || resolve == nil {
				return "", nil, ErrInvalid
			}
			f, e := resolve(uid)
			if e != nil {
				return "", nil, e
			}
			if !hash.MatchString(f.Hash) || f.URI != "commercial_invoices/"+f.Hash+".pdf" || f.Name == "" {
				return "", nil, ErrInvalid
			}
			out["invoice"] = map[string]any{"invoice_no": no, "issue_date": date, "file_hash": f.Hash, "file_name": f.Name, "file_uri": f.URI}
		}
	}
	p, e := json.Marshal(out)
	return req, p, e
}
