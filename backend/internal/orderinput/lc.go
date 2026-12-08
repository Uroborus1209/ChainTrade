package orderinput

import (
	"encoding/json"
	"sort"
	"strings"
)

// 构建信用证业务请求
func BuildLC(method, order, app, lc, amend string, raw []byte, resolve Resolver) (string, []byte, error) {
	keys := []string{"request_id"}
	numbers := []string{}
	terms, pdf, hasReason, requiredReason := false, false, false, false
	switch method {
	case "CreateLCApplication":
		keys = append(keys, "application_id")
		numbers = append(numbers, "contract_version")
		terms = true
	case "UpdateLCApplicationDraft":
		numbers = append(numbers, "expected_revision")
		terms = true
	case "SubmitLCApplication":
		numbers = append(numbers, "expected_revision")
	case "WithdrawLCApplication", "RejectLCApplication":
		numbers = append(numbers, "expected_revision")
		hasReason = true
		requiredReason = true
	case "ApproveLCApplication":
		keys = append(keys, "lc_id")
		numbers = append(numbers, "expected_application_revision", "expected_order_revision")
		pdf = true
		hasReason = true
	case "AcceptLC", "ObjectLC":
		numbers = append(numbers, "expected_revision")
		hasReason = true
		requiredReason = method == "ObjectLC"
	case "ProposeLCAmendment":
		keys = append(keys, "amendment_id")
		numbers = append(numbers, "expected_revision")
		terms = true
		hasReason = true
		requiredReason = true
	case "ApproveLCAmendment", "RejectLCAmendment", "AcceptLCAmendment", "RejectLCAmendmentByBeneficiary":
		numbers = append(numbers, "expected_revision", "expected_amendment_revision")
		hasReason = true
		pdf = method == "ApproveLCAmendment"
		requiredReason = method == "RejectLCAmendment" || method == "RejectLCAmendmentByBeneficiary"
	default:
		return "", nil, ErrInvalid
	}
	if terms {
		numbers = append(numbers, "expiry_at", "latest_shipment_at", "presentation_days")
		keys = append(keys, "required_documents", "additional_terms")
	}
	keys = append(keys, numbers...)
	if pdf {
		keys = append(keys, "upload_id")
	}
	if hasReason {
		keys = append(keys, "reason")
	}
	m, e := object(raw, keys)
	if e != nil {
		return "", nil, e
	}
	req := getString(m, "request_id")
	if !id.MatchString(req) || !id.MatchString(order) {
		return "", nil, ErrInvalid
	}
	out := map[string]any{"request_id": req, "order_id": order}
	if method == "CreateLCApplication" {
		app = getString(m, "application_id")
	}
	if method == "ApproveLCApplication" {
		lc = getString(m, "lc_id")
	}
	if method == "ProposeLCAmendment" {
		amend = getString(m, "amendment_id")
	}
	if strings.HasSuffix(method, "LCApplication") || method == "UpdateLCApplicationDraft" {
		if !id.MatchString(app) {
			return "", nil, ErrInvalid
		}
		out["application_id"] = app
	}
	if method == "ApproveLCApplication" || !strings.Contains(method, "LCApplication") {
		if !id.MatchString(lc) {
			return "", nil, ErrInvalid
		}
		out["lc_id"] = lc
	}
	if strings.Contains(method, "LCAmendment") {
		if !id.MatchString(amend) {
			return "", nil, ErrInvalid
		}
		out["amendment_id"] = amend
	}
	for _, k := range numbers {
		v := integer(m, k)
		if v < 1 {
			return "", nil, ErrInvalid
		}
		out[k] = v
	}
	if hasReason {
		if !reason(m, "reason", requiredReason) {
			return "", nil, ErrInvalid
		}
		out["reason"] = getString(m, "reason")
	}
	if terms {
		if integer(m, "latest_shipment_at") > integer(m, "expiry_at") || integer(m, "presentation_days") > 365 {
			return "", nil, ErrInvalid
		}
		var ds []string
		if json.Unmarshal(m["required_documents"], &ds) != nil || len(ds) < 1 || len(ds) > 5 {
			return "", nil, ErrInvalid
		}
		seen := map[string]bool{}
		for _, d := range ds {
			switch d {
			case "TRADE_CONTRACT", "COMMERCIAL_INVOICE", "BILL_OF_LADING", "CERTIFICATE_OF_ORIGIN", "CUSTOMS_DECLARATION":
			default:
				return "", nil, ErrInvalid
			}
			if seen[d] {
				return "", nil, ErrInvalid
			}
			seen[d] = true
		}
		sort.Strings(ds)
		out["required_documents"] = ds
		var t string
		if m["additional_terms"] != nil && json.Unmarshal(m["additional_terms"], &t) != nil {
			return "", nil, ErrInvalid
		}
		t = strings.TrimSpace(t)
		if len(t) > 4096 || !text(t, 4096, false) {
			return "", nil, ErrInvalid
		}
		out["additional_terms"] = t
	}
	if pdf {
		u := getString(m, "upload_id")
		if !uploadID.MatchString(u) || resolve == nil {
			return "", nil, ErrInvalid
		}
		f, e := resolve(u)
		if e != nil {
			return "", nil, e
		}
		if !hash.MatchString(f.Hash) || f.URI != "letters_of_credit/"+f.Hash+".pdf" || !text(f.Name, 256, true) || strings.ContainsAny(f.Name, "/\\") || !strings.HasSuffix(strings.ToLower(f.Name), ".pdf") {
			return "", nil, ErrInvalid
		}
		out["file_hash"] = f.Hash
		out["file_uri"] = f.URI
		out["file_name"] = f.Name
	}
	b, e := json.Marshal(out)
	return req, b, e
}
