// 业务请求解析与标准化
package orderinput

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"
)

var ErrInvalid = errors.New("invalid order request")
var id = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
var currency = regexp.MustCompile(`^[A-Z]{3}$`)
var uploadID = regexp.MustCompile(`^[0-9a-f]{32}$`)
var hash = regexp.MustCompile(`^[0-9a-f]{64}$`)

type PDF struct{ Hash, Name, URI string }
type Resolver func(string) (PDF, error)
type Data struct {
	GoodsName       string `json:"goods_name"`
	GoodsDesc       string `json:"goods_desc"`
	Quantity        int64  `json:"quantity"`
	QuantityUnit    string `json:"quantity_unit"`
	Amount          int64  `json:"amount"`
	Currency        string `json:"currency"`
	DeparturePort   string `json:"departure_port"`
	DestinationPort string `json:"destination_port"`
	TradeTerm       string `json:"trade_term"`
	UploadID        string `json:"upload_id"`
}

var dataKeys = []string{"goods_name", "goods_desc", "quantity", "quantity_unit", "amount", "currency", "departure_port", "destination_port", "trade_term", "upload_id"}

func text(s string, max int, required bool) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0) && utf8.RuneCountInString(s) <= max && (!required || strings.TrimSpace(s) != "")
}
func validData(d Data) bool {
	if !text(d.GoodsName, 256, true) || !text(d.GoodsDesc, 4096, false) || d.Quantity <= 0 || !text(d.QuantityUnit, 32, true) || d.Amount <= 0 || !currency.MatchString(d.Currency) || !text(d.DeparturePort, 256, true) || !text(d.DestinationPort, 256, true) || !uploadID.MatchString(d.UploadID) {
		return false
	}
	switch d.TradeTerm {
	case "EXW", "FCA", "CPT", "CIP", "DAP", "DPU", "DDP", "FAS", "FOB", "CFR", "CIF":
		return true
	}
	return false
}

// 校验并解析请求对象
func object(raw []byte, keys []string) (map[string]json.RawMessage, error) {
	if len(raw) == 0 || len(raw) > 65536 || !utf8.Valid(raw) {
		return nil, ErrInvalid
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	tok, e := d.Token()
	if e != nil || tok != json.Delim('{') {
		return nil, ErrInvalid
	}
	allowed := map[string]bool{}
	for _, k := range keys {
		allowed[k] = true
	}
	out := map[string]json.RawMessage{}
	for d.More() {
		t, e := d.Token()
		k, ok := t.(string)
		if e != nil || !ok || !allowed[k] || out[k] != nil {
			return nil, ErrInvalid
		}
		var v json.RawMessage
		if d.Decode(&v) != nil || bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return nil, ErrInvalid
		}
		out[k] = v
	}
	if t, e := d.Token(); e != nil || t != json.Delim('}') || d.Decode(new(any)) != io.EOF {
		return nil, ErrInvalid
	}
	return out, nil
}
func getString(m map[string]json.RawMessage, k string) string {
	var v string
	_ = json.Unmarshal(m[k], &v)
	return v
}
func integer(m map[string]json.RawMessage, k string) int64 {
	var v int64
	if json.Unmarshal(m[k], &v) != nil {
		return 0
	}
	return v
}
func reason(m map[string]json.RawMessage, k string, required bool) bool {
	if len(m[k]) == 0 {
		return !required
	}
	var s string
	return json.Unmarshal(m[k], &s) == nil && text(s, 1024, required)
}
func fileData(m map[string]json.RawMessage, resolve Resolver) (map[string]json.RawMessage, error) {
	sub := map[string]json.RawMessage{}
	for _, k := range dataKeys {
		if v, ok := m[k]; ok {
			sub[k] = v
		}
	}
	raw, e := json.Marshal(sub)
	if e != nil {
		return nil, e
	}
	var d Data
	if json.Unmarshal(raw, &d) != nil || !validData(d) || resolve == nil {
		return nil, ErrInvalid
	}
	p, e := resolve(d.UploadID)
	if e != nil {
		return nil, e
	}
	if !hash.MatchString(p.Hash) || p.URI != "contracts/"+p.Hash+".pdf" || !text(p.Name, 256, true) || strings.ContainsAny(p.Name, "/\\") || !strings.HasSuffix(strings.ToLower(p.Name), ".pdf") {
		return nil, ErrInvalid
	}
	delete(sub, "upload_id")
	for k, v := range map[string]string{"pdf_hash": p.Hash, "pdf_name": p.Name, "pdf_uri": p.URI} {
		sub[k], _ = json.Marshal(v)
	}
	if sub["goods_desc"] == nil {
		sub["goods_desc"] = json.RawMessage(`""`)
	}
	out := map[string]json.RawMessage{}
	for k, v := range sub {
		var x any
		dec := json.NewDecoder(bytes.NewReader(v))
		dec.UseNumber()
		if dec.Decode(&x) != nil {
			return nil, ErrInvalid
		}
		out[k], _ = json.Marshal(x)
	}
	return out, nil
}

// 构建标准化合约请求
func Build(method, orderID, relatedID string, raw []byte, resolve Resolver) (string, string, []byte, error) {
	keys := []string{"request_id"}
	create := method == "CreateTradeOrder"
	proposal := method == "ProposeOrderAmendment"
	flat := create || method == "UpdateDraftOrder"
	if create {
		keys = append(keys, "order_id", "contract_no", "importer_id", "carrier_id", "bank_id")
	} else {
		keys = append(keys, "expected_revision")
	}
	if flat {
		keys = append(keys, dataKeys...)
	}
	switch method {
	case "CreateTradeOrder", "UpdateDraftOrder", "SubmitTradeOrder", "SendOrderForConfirmation":
	case "ConfirmTradeOrder":
		keys = append(keys, "expected_version")
	case "RejectTradeOrder":
		keys = append(keys, "expected_version", "reason")
	case "ProposeOrderAmendment":
		keys = append(keys, "expected_version", "amendment_id", "reason", "new_order_data")
	case "ApproveOrderAmendment", "RejectOrderAmendment", "ApproveOrderCancellation", "RejectOrderCancellation":
		keys = append(keys, "expected_version", "review_reason")
	case "CancelDraftOrder":
		keys = append(keys, "reason")
	case "ProposeOrderCancellation":
		keys = append(keys, "expected_version", "cancellation_id", "reason")
	default:
		return "", "", nil, ErrInvalid
	}
	m, e := object(raw, keys)
	if e != nil {
		return "", "", nil, e
	}
	req := getString(m, "request_id")
	if create {
		orderID = getString(m, "order_id")
	}
	if !id.MatchString(req) || !id.MatchString(orderID) {
		return "", "", nil, ErrInvalid
	}
	if !create && integer(m, "expected_revision") < 1 {
		return "", "", nil, ErrInvalid
	}
	if create {
		for _, k := range []string{"contract_no", "importer_id", "carrier_id", "bank_id"} {
			if !id.MatchString(getString(m, k)) {
				return "", "", nil, ErrInvalid
			}
		}
	}
	for _, k := range keys {
		if k == "expected_version" && integer(m, k) < 1 {
			return "", "", nil, ErrInvalid
		}
	}
	switch method {
	case "RejectTradeOrder", "ProposeOrderAmendment", "CancelDraftOrder", "ProposeOrderCancellation":
		if !reason(m, "reason", true) {
			return "", "", nil, ErrInvalid
		}
	case "ApproveOrderAmendment", "ApproveOrderCancellation", "RejectOrderAmendment", "RejectOrderCancellation":
		if !id.MatchString(relatedID) || !reason(m, "review_reason", strings.HasPrefix(method, "Reject")) {
			return "", "", nil, ErrInvalid
		}
		key := "amendment_id"
		if strings.HasSuffix(method, "Cancellation") {
			key = "cancellation_id"
		}
		m[key], _ = json.Marshal(relatedID)
		if m["review_reason"] == nil {
			m["review_reason"] = json.RawMessage(`""`)
		}
	}
	if proposal || method == "ProposeOrderCancellation" {
		key := "amendment_id"
		if !proposal {
			key = "cancellation_id"
		}
		if !id.MatchString(getString(m, key)) {
			return "", "", nil, ErrInvalid
		}
	}
	if flat {
		data, e := fileData(m, resolve)
		if e != nil {
			return "", "", nil, e
		}
		for _, k := range dataKeys {
			delete(m, k)
		}
		for k, v := range data {
			m[k] = v
		}
	}
	if proposal {
		sub, e := object(m["new_order_data"], dataKeys)
		if e != nil {
			return "", "", nil, e
		}
		data, e := fileData(sub, resolve)
		if e != nil {
			return "", "", nil, e
		}
		m["new_order_data"], e = json.Marshal(data)
		if e != nil {
			return "", "", nil, e
		}
	}
	m["order_id"], _ = json.Marshal(orderID)
	for k, v := range m {
		var x any
		d := json.NewDecoder(bytes.NewReader(v))
		d.UseNumber()
		if d.Decode(&x) != nil {
			return "", "", nil, ErrInvalid
		}
		m[k], _ = json.Marshal(x)
	}
	b, e := json.Marshal(m)
	if e != nil || len(b) > 65536 {
		return "", "", nil, ErrInvalid
	}
	return orderID, req, b, nil
}
