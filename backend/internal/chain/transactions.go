package chain

import (
	"bytes"
	"context"
	"cross_border_trade_app/internal/config"
	"encoding/json"
	"errors"
	"regexp"
)

var ErrWritesDisabled = errors.New("chain writes disabled")
var ErrUnconfirmed = errors.New("transaction outcome unconfirmed")
var txPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

type orderMethod struct{ action, role string }

var orderMethods = map[string]orderMethod{
	"CreateTradeOrder": {"CREATE", "exporter"}, "UpdateDraftOrder": {"UPDATE_DRAFT", "exporter"},
	"SubmitTradeOrder": {"SUBMIT", "exporter"}, "SendOrderForConfirmation": {"SEND_CONFIRMATION", "exporter"},
	"ConfirmTradeOrder": {"CONFIRM", "importer"}, "RejectTradeOrder": {"REJECT", "importer"},
	"ProposeOrderAmendment": {"PROPOSE_AMENDMENT", "importer"}, "ApproveOrderAmendment": {"APPROVE_AMENDMENT", "exporter"}, "RejectOrderAmendment": {"REJECT_AMENDMENT", "exporter"},
	"CancelDraftOrder": {"CANCEL_DRAFT", "exporter"}, "ProposeOrderCancellation": {"PROPOSE_CANCELLATION", "parties"}, "ApproveOrderCancellation": {"APPROVE_CANCELLATION", "parties"}, "RejectOrderCancellation": {"REJECT_CANCELLATION", "parties"},
}

func AllowedOrderMethod(role, method string) bool {
	m, ok := orderMethods[method]
	return ok && (role == m.role || m.role == "parties" && (role == "exporter" || role == "importer"))
}

// Command：封装内部业务调用参数。
type Command struct {
	Method, BusinessID, RequestID string
	Payload                       json.RawMessage
}

func (c Command) Valid(role string) bool {
	if !(AllowedOrderMethod(role, c.Method) || AllowedDocumentMethod(role, c.Method) || AllowedLCMethod(role, c.Method) || AllowedBLMethod(role, c.Method) || AllowedRegShipmentMethod(role, c.Method) || AllowedInspectionOriginMethod(role, c.Method) || AllowedCustomsMethod(role, c.Method) || AllowedPresentationMethod(role, c.Method) || role == "carrier" && IsDeliveryMethod(c.Method)) || !validID(c.BusinessID) || !validID(c.RequestID) || len(c.Payload) > 65536 {
		return false
	}
	var p struct {
		OrderID    string `json:"order_id"`
		RequestID  string `json:"request_id"`
		DocumentID string `json:"document_id"`
	}
	return json.Unmarshal(c.Payload, &p) == nil && p.OrderID == c.BusinessID && p.RequestID == c.RequestID && (!IsDocumentMethod(c.Method) || validID(p.DocumentID))
}

type Evidence struct {
	TxID      string
	Outcome   string
	Result    json.RawMessage
	ErrorCode string
}

// ledgerTransport：扩展链上交易提交能力。
type ledgerTransport interface {
	submitOrder(method, txID string, payload []byte) error
	committedOrder(method, txID string, payload []byte, org string) (Response, error)
}
type Transactions struct {
	manager *Manager
	enabled bool
}

func NewTransactions(m *Manager, enabled bool) *Transactions { return &Transactions{m, enabled} }
func (g *Transactions) Enabled() bool                        { return g.enabled }
func (g *Transactions) Submit(ctx context.Context, role, txID string, c Command) error {
	if !g.enabled {
		return ErrWritesDisabled
	}
	if !txPattern.MatchString(txID) || !c.Valid(role) {
		return ErrProtocol
	}
	_, e := g.manager.use(ctx, role, func(t Transport, _ Caller) (json.RawMessage, error) {
		x, ok := t.(ledgerTransport)
		if !ok {
			return nil, ErrTransport
		}
		raw, err := run(t, "GetContractInfo", nil)
		if err != nil || !config.EqualJSON(raw, []byte(`{"contract_name":"CrossBorderTradeContractR1","version":"1.1.1","stage":"trade_settlement_and_order_completion"}`)) {
			return nil, ErrProtocol
		}
		return nil, x.submitOrder(c.Method, txID, c.Payload)
	})
	return e
}

type orderEvidenceResult struct {
	OrderID   string `json:"order_id"`
	RequestID string `json:"request_id"`
	TxID      string `json:"tx_id"`
	Status    string `json:"status"`
	Version   int64  `json:"version"`
	Revision  int64  `json:"revision"`
	RelatedID string `json:"related_id"`
}

func verifyOrderHistory(t Transport, caller Caller, txID string, c Command, result orderEvidenceResult) error {
	start := int64(0)
	for page := 0; page < 100; page++ {
		p, _ := json.Marshal(map[string]any{"order_id": c.BusinessID, "start_sequence": start, "limit": 100})
		raw, err := run(t, "ListOrderHistory", map[string][]byte{"data": p})
		if err != nil {
			return err
		}
		var h struct {
			OrderID string `json:"order_id"`
			Next    int64  `json:"next_sequence"`
			More    bool   `json:"has_more"`
			Items   []struct {
				OrderID   string `json:"order_id"`
				Operation string `json:"operation"`
				Operator  string `json:"operator_id"`
				Org       string `json:"operator_org"`
				RequestID string `json:"request_id"`
				TxID      string `json:"tx_id"`
				Status    string `json:"new_status"`
				Version   int64  `json:"new_version"`
				Revision  int64  `json:"new_revision"`
				RelatedID string `json:"related_id"`
			} `json:"items"`
		}
		if json.Unmarshal(raw, &h) != nil || h.OrderID != c.BusinessID || len(h.Items) > 100 {
			return ErrUnconfirmed
		}
		for _, v := range h.Items {
			if v.TxID == txID {
				if v.OrderID != c.BusinessID || v.Operation != orderMethods[c.Method].action || v.Operator != caller.Identity.ID || v.Org != caller.Org || v.RequestID != c.RequestID || v.Status != result.Status || v.Version != result.Version || v.Revision != result.Revision || v.RelatedID != result.RelatedID {
					return ErrUnconfirmed
				}
				return nil
			}
		}
		if !h.More || h.Next <= start {
			return ErrUnconfirmed
		}
		start = h.Next
	}
	return ErrUnconfirmed
}

func (g *Transactions) Verify(ctx context.Context, role, txID string, c Command) (Evidence, error) {
	if IsDeliveryMethod(c.Method) {
		return g.verifyDelivery(ctx, role, txID, c)
	}
	if IsPresentationMethod(c.Method) {
		return g.verifyPresentation(ctx, role, txID, c)
	}
	if IsCustomsMethod(c.Method) {
		return g.verifyCustoms(ctx, role, txID, c)
	}
	if IsInspectionOriginMethod(c.Method) {
		return g.verifyInspectionOrigin(ctx, role, txID, c)
	}
	if IsGrantMethod(c.Method) || IsShipmentMethod(c.Method) {
		return g.verifyRegShipment(ctx, role, txID, c)
	}
	if IsBLMethod(c.Method) {
		return g.verifyBL(ctx, role, txID, c)
	}
	if IsLCMethod(c.Method) {
		return g.verifyLC(ctx, role, txID, c)
	}
	if IsDocumentMethod(c.Method) {
		return g.verifyDocument(ctx, role, txID, c)
	}
	var out Evidence
	if !txPattern.MatchString(txID) || !c.Valid(role) {
		return out, ErrProtocol
	}
	var actor Caller
	var receipt Response
	var result orderEvidenceResult
	var fallback bool
	_, e := g.manager.use(ctx, role, func(t Transport, caller Caller) (json.RawMessage, error) {
		x, ok := t.(ledgerTransport)
		if !ok {
			return nil, ErrTransport
		}
		r, err := x.committedOrder(c.Method, txID, c.Payload, caller.Org)
		if err != nil || r.TxID != txID || !r.HasContract {
			return nil, ErrUnconfirmed
		}
		if r.Code != 0 || r.ContractCode != 0 {
			if !errorCode.Match(r.Result) || len(r.Result) > 128 {
				return nil, ErrUnconfirmed
			}
			out = Evidence{TxID: txID, Outcome: "REJECTED", ErrorCode: string(r.Result)}
			return nil, nil
		}
		if len(r.Result) > 65536 || json.Unmarshal(r.Result, &result) != nil || result.OrderID != c.BusinessID || result.RequestID != c.RequestID || result.TxID != txID || result.Revision < 1 || result.Version < 0 || result.Status == "" {
			return nil, ErrUnconfirmed
		}
		actor = caller
		receipt = r
		err = verifyOrderHistory(t, actor, txID, c, result)
		if err != nil {
			var b *BusinessError
			if role == "importer" && c.Method == "RejectTradeOrder" && result.Status == "DRAFT" && errors.As(err, &b) && (b.Code == "ERR_PERMISSION_DENIED" || b.Code == "ERR_ORDER_NOT_FOUND") {
				fallback = true
				return nil, nil
			}
			return nil, ErrUnconfirmed
		}
		out = Evidence{TxID: txID, Outcome: "SUCCESS", Result: bytes.Clone(r.Result)}
		return nil, nil
	})
	if e != nil || !fallback {
		return out, e
	}
	_, e = g.manager.use(ctx, "exporter", func(t Transport, exporter Caller) (json.RawMessage, error) {
		p, _ := json.Marshal(map[string]string{"order_id": c.BusinessID})
		raw, err := run(t, "GetTradeOrder", map[string][]byte{"data": p})
		if err != nil {
			return nil, ErrUnconfirmed
		}
		var order struct {
			ID       string `json:"order_id"`
			Exporter string `json:"exporter_id"`
			Importer string `json:"importer_id"`
		}
		if json.Unmarshal(raw, &order) != nil || order.ID != c.BusinessID || order.Exporter != exporter.Identity.ID || order.Importer != actor.Identity.ID {
			return nil, ErrUnconfirmed
		}
		if verifyOrderHistory(t, actor, txID, c, result) != nil {
			return nil, ErrUnconfirmed
		}
		out = Evidence{TxID: txID, Outcome: "SUCCESS", Result: bytes.Clone(receipt.Result)}
		return nil, nil
	})
	return out, e
}
