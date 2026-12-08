package httpapi

import (
	"context"
	"cross_border_trade_app/internal/accounts"
	"cross_border_trade_app/internal/chain"
	"cross_border_trade_app/internal/config"
	"cross_border_trade_app/internal/files"
	"cross_border_trade_app/internal/operations"
	"encoding/json"
)

func needsReference(method string) bool {
	switch method {
	case "CreateTradeOrder", "UpdateDraftOrder", "SubmitTradeOrder", "ProposeOrderAmendment", "ApproveOrderAmendment":
		return true
	}
	return false
}

// 查询业务文件关联状态
func (s OrderService) ReferenceStatus(ctx context.Context, a accounts.Account, o operations.Operation) string {
	if !needsReference(o.Method) {
		return "NOT_REQUIRED"
	}
	if o.Outcome != "SUCCESS" {
		return "NOT_CONFIRMED"
	}
	if e := s.recordReference(ctx, a, o); e != nil {
		return "PENDING_RECONCILIATION"
	}
	return "RECORDED"
}
func (s OrderService) recordReference(ctx context.Context, a accounts.Account, o operations.Operation) error {
	if o.AccountID != a.ID || o.IdentityID != a.IdentityID || o.Outcome != "SUCCESS" || s.Operations.Gateway == nil {
		return files.ErrInvalid
	}
	var result struct {
		OrderID   string `json:"order_id"`
		RequestID string `json:"request_id"`
		TxID      string `json:"tx_id"`
		Version   int64  `json:"version"`
		Revision  int64  `json:"revision"`
		RelatedID string `json:"related_id"`
	}
	if json.Unmarshal(o.Result, &result) != nil || result.OrderID != o.BusinessID || result.RequestID != o.RequestID || result.TxID != o.TxID || result.Revision < 1 || result.Version < 0 {
		return chain.ErrProtocol
	}
	ev, e := s.Operations.Gateway.Verify(ctx, a.Username, o.TxID, chain.Command{Method: o.Method, BusinessID: o.BusinessID, RequestID: o.RequestID, Payload: o.Payload})
	if e != nil {
		return e
	}
	if ev.TxID != o.TxID || ev.Outcome != "SUCCESS" || !config.EqualJSON(ev.Result, o.Result) {
		return chain.ErrUnconfirmed
	}
	var k files.BusinessKey
	var p pdfMetadata
	var at int64
	switch o.Method {
	case "CreateTradeOrder", "UpdateDraftOrder":
		if json.Unmarshal(o.Payload, &p) != nil {
			return chain.ErrProtocol
		}
		k = files.BusinessKey{Type: "ORDER_DRAFT", ID: o.BusinessID, Version: result.Revision}
		at, e = s.historyTime(ctx, a, o, result.Revision)
		if e != nil {
			return e
		}
	case "ProposeOrderAmendment":
		var req struct {
			ID      string      `json:"amendment_id"`
			Data    pdfMetadata `json:"new_order_data"`
			Version int64       `json:"expected_version"`
		}
		if json.Unmarshal(o.Payload, &req) != nil || req.ID != result.RelatedID {
			return chain.ErrProtocol
		}
		v, e := s.amendment(ctx, a, o.BusinessID, req.ID)
		if e != nil {
			return e
		}
		if v.TxID != o.TxID || v.Applicant != a.IdentityID || v.OldVersion != req.Version || v.Data != req.Data {
			return chain.ErrUnconfirmed
		}
		k = files.BusinessKey{Type: "ORDER_AMENDMENT", ID: req.ID, Version: req.Version}
		p = v.Data
		at = v.At
	case "SubmitTradeOrder", "ApproveOrderAmendment":
		v, e := s.version(ctx, a, o.BusinessID, result.Version)
		if e != nil {
			return e
		}
		want := "SUBMIT"
		if o.Method == "ApproveOrderAmendment" {
			want = "APPROVE_AMENDMENT"
		}
		if v.TxID != o.TxID || v.Operator != a.IdentityID || v.Operation != want {
			return chain.ErrUnconfirmed
		}
		k = files.BusinessKey{Type: "ORDER_VERSION", ID: o.BusinessID, Version: result.Version}
		p = v.Data.pdfMetadata
		at = v.At
	default:
		return files.ErrInvalid
	}
	return s.Files.RecordVerifiedBusinessReference(ctx, a.ID, k, o.TxID, func(_ context.Context, owner int64, key files.BusinessKey, tx string) (files.ConfirmedFile, error) {
		if owner != a.ID || key != k || tx != o.TxID {
			return files.ConfirmedFile{}, files.ErrInvalid
		}
		return files.ConfirmedFile{File: p.file(k), TxID: tx, ConfirmedAt: at}, nil
	})
}
func (s OrderService) historyTime(ctx context.Context, a accounts.Account, o operations.Operation, revision int64) (int64, error) {
	start := int64(0)
	for i := 0; i < 100; i++ {
		raw, e := s.Queries.OrderHistory(ctx, a.Username, o.BusinessID, start, 100)
		if e != nil {
			return 0, e
		}
		var h struct {
			OrderID string `json:"order_id"`
			Next    int64  `json:"next_sequence"`
			More    bool   `json:"has_more"`
			Items   []struct {
				TxID      string `json:"tx_id"`
				OrderID   string `json:"order_id"`
				Revision  int64  `json:"new_revision"`
				Operator  string `json:"operator_id"`
				RequestID string `json:"request_id"`
				At        int64  `json:"timestamp"`
			} `json:"items"`
		}
		if json.Unmarshal(raw, &h) != nil || h.OrderID != o.BusinessID || len(h.Items) > 100 {
			return 0, chain.ErrProtocol
		}
		for _, r := range h.Items {
			if r.TxID == o.TxID {
				if r.OrderID != o.BusinessID || r.Revision != revision || r.Operator != a.IdentityID || r.RequestID != o.RequestID || r.At <= 0 {
					return 0, chain.ErrUnconfirmed
				}
				return r.At, nil
			}
		}
		if !h.More || h.Next <= start {
			break
		}
		start = h.Next
	}
	return 0, chain.ErrUnconfirmed
}
