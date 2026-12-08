package orderinput

import "encoding/json"

// 构建单证业务请求
func BuildDocument(method, order, doc string, raw []byte, upload Resolver, original func(int64) (PDF, error)) (string, []byte, error) {
	if !id.MatchString(order) {
		return "", nil, ErrInvalid
	}
	keys := []string{"request_id"}
	switch method {
	case "CreateDocument":
		keys = append(keys, "document_id", "contract_version")
	case "UpdateDocumentDraft", "CreateDocumentVersion":
		keys = append(keys, "expected_revision", "upload_id")
	case "SubmitDocument":
		keys = append(keys, "expected_revision")
	case "ApproveDocument", "RejectDocument":
		keys = append(keys, "expected_revision", "reason")
	default:
		return "", nil, ErrInvalid
	}
	m, e := object(raw, keys)
	if e != nil {
		return "", nil, e
	}
	req := getString(m, "request_id")
	if method == "CreateDocument" {
		doc = getString(m, "document_id")
	}
	if !id.MatchString(req) || !id.MatchString(doc) {
		return "", nil, ErrInvalid
	}
	out := map[string]any{"order_id": order, "document_id": doc, "request_id": req}
	var f PDF
	hasFile := false
	if method == "CreateDocument" {
		v := integer(m, "contract_version")
		if v < 1 || original == nil {
			return "", nil, ErrInvalid
		}
		out["contract_version"] = v
		out["document_type"] = "TRADE_CONTRACT"
		f, e = original(v)
		hasFile = true
	} else {
		rev := integer(m, "expected_revision")
		if rev < 1 {
			return "", nil, ErrInvalid
		}
		out["expected_revision"] = rev
		switch method {
		case "UpdateDocumentDraft", "CreateDocumentVersion":
			u := getString(m, "upload_id")
			if !uploadID.MatchString(u) || upload == nil {
				return "", nil, ErrInvalid
			}
			f, e = upload(u)
			hasFile = true
		case "ApproveDocument", "RejectDocument":
			if !reason(m, "reason", method == "RejectDocument") {
				return "", nil, ErrInvalid
			}
			out["reason"] = getString(m, "reason")
		}
	}
	if e != nil {
		return "", nil, e
	}
	if hasFile {
		if !hash.MatchString(f.Hash) || f.Name == "" || f.URI != "contracts/"+f.Hash+".pdf" {
			return "", nil, ErrInvalid
		}
		out["file_hash"] = f.Hash
		out["file_name"] = f.Name
		out["file_uri"] = f.URI
	}
	b, e := json.Marshal(out)
	return req, b, e
}
