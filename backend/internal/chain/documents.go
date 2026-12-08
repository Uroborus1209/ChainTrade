package chain

import (
	"bytes"
	"context"
	"encoding/json"
)

var documentMethods = map[string]string{"CreateDocument": "exporter", "UpdateDocumentDraft": "exporter", "SubmitDocument": "exporter", "CreateDocumentVersion": "exporter", "ApproveDocument": "importer", "RejectDocument": "importer"}

func IsDocumentMethod(method string) bool { _, ok := documentMethods[method]; return ok }
func AllowedDocumentMethod(role, method string) bool {
	r, ok := documentMethods[method]
	return ok && r == role
}

type DocumentFile struct {
	Hash string `json:"file_hash"`
	Name string `json:"file_name"`
	URI  string `json:"file_uri"`
}
type DocumentMaster struct {
	ID               string `json:"document_id"`
	OrderID          string `json:"order_id"`
	Type             string `json:"document_type"`
	ContractVersion  int64  `json:"contract_version"`
	Revision         int64  `json:"revision"`
	LatestVersion    int64  `json:"latest_version"`
	EffectiveVersion int64  `json:"effective_version"`
	PendingVersion   int64  `json:"pending_version"`
}
type DocumentVersion struct {
	ID      string `json:"document_id"`
	Version int64  `json:"version"`
	Status  string `json:"status"`
	DocumentFile
}
type DocumentDetail struct {
	Document  DocumentMaster   `json:"document"`
	Latest    *DocumentVersion `json:"latest"`
	Effective *DocumentVersion `json:"effective"`
	Pending   *DocumentVersion `json:"pending"`
}
type DocumentResult struct {
	OrderID          string `json:"order_id"`
	DocumentID       string `json:"document_id"`
	RequestID        string `json:"request_id"`
	TxID             string `json:"tx_id"`
	Status           string `json:"status"`
	ContractVersion  int64  `json:"contract_version"`
	Version          int64  `json:"version"`
	Revision         int64  `json:"revision"`
	EffectiveVersion int64  `json:"effective_version"`
	PendingVersion   int64  `json:"pending_version"`
}
type DocumentEvent struct {
	ID        string       `json:"document_id"`
	Version   int64        `json:"document_version"`
	Revision  int64        `json:"revision"`
	Action    string       `json:"action"`
	Operator  string       `json:"operator_id"`
	Role      string       `json:"operator_role"`
	RequestID string       `json:"request_id"`
	TxID      string       `json:"tx_id"`
	Status    string       `json:"new_status"`
	File      DocumentFile `json:"new_file"`
	At        int64        `json:"timestamp"`
}

func ParseTradeDocument(raw []byte, order, id string) (DocumentDetail, error) {
	var d DocumentDetail
	if json.Unmarshal(raw, &d) != nil || d.Document.ID != id || d.Document.OrderID != order || d.Document.ContractVersion < 1 || d.Document.Revision < 1 {
		return d, ErrProtocol
	}
	if d.Document.Type != "TRADE_CONTRACT" {
		return d, &BusinessError{Code: "ERR_DOCUMENT_NOT_FOUND"}
	}
	return d, nil
}
func (m *Manager) Document(ctx context.Context, role, order, id string) (json.RawMessage, error) {
	if !validID(order) || !validID(id) {
		return nil, ErrProtocol
	}
	return m.orderRead(ctx, role, "GetDocument", map[string]string{"order_id": order, "document_id": id})
}
func (m *Manager) DocumentList(ctx context.Context, role, order, cursor string, n int) (json.RawMessage, error) {
	if !validID(order) || (cursor != "" && !validID(cursor)) || n < 1 || n > 100 {
		return nil, ErrProtocol
	}
	return m.orderRead(ctx, role, "ListOrderDocuments", map[string]any{"order_id": order, "cursor": cursor, "limit": n})
}
func (m *Manager) DocumentVersion(ctx context.Context, role, order, id string, v int64) (json.RawMessage, error) {
	if !validID(order) || !validID(id) || v < 1 {
		return nil, ErrProtocol
	}
	return m.orderRead(ctx, role, "GetDocumentVersion", map[string]any{"order_id": order, "document_id": id, "version": v})
}
func (m *Manager) DocumentPages(ctx context.Context, role, order, id string, start int64, n int, history bool) (json.RawMessage, error) {
	if !validID(order) || !validID(id) || start < 0 || n < 1 || n > 100 {
		return nil, ErrProtocol
	}
	method, key := "ListDocumentVersions", "start_version"
	if history {
		method, key = "GetDocumentHistory", "start_revision"
	}
	return m.orderRead(ctx, role, method, map[string]any{"order_id": order, "document_id": id, key: start, "limit": n})
}
func (m *Manager) DocumentHash(ctx context.Context, role, order, id string, v int64, hash string) (json.RawMessage, error) {
	if !validID(order) || !validID(id) || v < 1 || !txPattern.MatchString(hash) {
		return nil, ErrProtocol
	}
	return m.orderRead(ctx, role, "VerifyDocumentHash", map[string]any{"order_id": order, "document_id": id, "version": v, "file_hash": hash})
}

// parseDocumentEvent：解析并校验不可变单证事件。
func parseDocumentEvent(raw []byte, c Command, r DocumentResult, actor, role string) (DocumentEvent, error) {
	var p struct {
		ID    string          `json:"document_id"`
		Items []DocumentEvent `json:"items"`
	}
	if json.Unmarshal(raw, &p) != nil || p.ID != r.DocumentID || len(p.Items) != 1 {
		return DocumentEvent{}, ErrUnconfirmed
	}
	h := p.Items[0]
	if h.ID != r.DocumentID || h.Version != r.Version || h.Revision != r.Revision || h.Action != c.Method || h.Operator != actor || h.Role != role || h.RequestID != c.RequestID || h.TxID != r.TxID || h.Status != r.Status || h.At <= 0 {
		return DocumentEvent{}, ErrUnconfirmed
	}
	if c.Method == "CreateDocument" || c.Method == "CreateDocumentVersion" || c.Method == "UpdateDocumentDraft" {
		var f DocumentFile
		if json.Unmarshal(c.Payload, &f) != nil || f != h.File {
			return DocumentEvent{}, ErrUnconfirmed
		}
	}
	return h, nil
}
func (g *Transactions) verifyDocument(ctx context.Context, role, tx string, c Command) (Evidence, error) {
	var out Evidence
	if !txPattern.MatchString(tx) || !c.Valid(role) {
		return out, ErrProtocol
	}
	_, e := g.manager.use(ctx, role, func(t Transport, a Caller) (json.RawMessage, error) {
		x, ok := t.(ledgerTransport)
		if !ok {
			return nil, ErrTransport
		}
		r, err := x.committedOrder(c.Method, tx, c.Payload, a.Org)
		if err != nil || r.TxID != tx || !r.HasContract {
			return nil, ErrUnconfirmed
		}
		if r.Code != 0 || r.ContractCode != 0 {
			if !errorCode.Match(r.Result) || len(r.Result) > 128 {
				return nil, ErrUnconfirmed
			}
			out = Evidence{TxID: tx, Outcome: "REJECTED", ErrorCode: string(r.Result)}
			return nil, nil
		}
		var v DocumentResult
		var req struct {
			ID       string `json:"document_id"`
			CV       int64  `json:"contract_version"`
			Revision int64  `json:"expected_revision"`
		}
		if len(r.Result) > 65536 || json.Unmarshal(r.Result, &v) != nil || json.Unmarshal(c.Payload, &req) != nil || v.OrderID != c.BusinessID || v.DocumentID != req.ID || v.RequestID != c.RequestID || v.TxID != tx || v.Version < 1 || v.ContractVersion < 1 || v.Revision < 1 || v.Status == "" {
			return nil, ErrUnconfirmed
		}
		if c.Method == "CreateDocument" {
			if v.ContractVersion != req.CV || v.Revision != 1 || v.Version != 1 {
				return nil, ErrUnconfirmed
			}
		} else if req.Revision < 1 || v.Revision-1 != req.Revision {
			return nil, ErrUnconfirmed
		}
		p, _ := json.Marshal(map[string]any{"order_id": c.BusinessID, "document_id": req.ID})
		raw, err := run(t, "GetDocument", map[string][]byte{"data": p})
		if err != nil {
			return nil, ErrUnconfirmed
		}
		d, err := ParseTradeDocument(raw, c.BusinessID, req.ID)
		if err != nil || d.Document.ContractVersion != v.ContractVersion || d.Document.Revision < v.Revision {
			return nil, ErrUnconfirmed
		}
		p, _ = json.Marshal(map[string]any{"order_id": c.BusinessID, "document_id": req.ID, "start_revision": v.Revision, "limit": 1})
		raw, err = run(t, "GetDocumentHistory", map[string][]byte{"data": p})
		if err != nil {
			return nil, ErrUnconfirmed
		}
		if _, err = parseDocumentEvent(raw, c, v, a.Identity.ID, a.Identity.Role); err != nil {
			return nil, err
		}
		out = Evidence{TxID: tx, Outcome: "SUCCESS", Result: bytes.Clone(r.Result)}
		return nil, nil
	})
	return out, e
}

// DocumentEvent：记录单证不可变事件。
func (m *Manager) DocumentEvent(ctx context.Context, role, actor string, c Command, r DocumentResult) (DocumentEvent, error) {
	raw, e := m.DocumentPages(ctx, role, c.BusinessID, r.DocumentID, r.Revision, 1, true)
	if e != nil {
		return DocumentEvent{}, e
	}
	return parseDocumentEvent(raw, c, r, actor, map[string]string{"exporter": "EXPORTER", "importer": "IMPORTER"}[role])
}
