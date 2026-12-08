package chain

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

var presentationMethods = map[string]string{"CreateLCPresentation": "exporter", "UpdateLCPresentationDraft": "exporter", "SubmitLCPresentation": "exporter", "WithdrawLCPresentation": "exporter", "RejectLCPresentation": "bank", "ApproveLCPresentation": "bank"}

func IsPresentationMethod(m string) bool { _, ok := presentationMethods[m]; return ok }
func AllowedPresentationMethod(role, m string) bool {
	return IsPresentationMethod(m) && presentationMethods[m] == role
}
func PresentationReader(role, m string) bool {
	party := role == "exporter" || role == "importer" || role == "bank"
	switch m {
	case "GetLCPresentationEligibility":
		return role == "exporter"
	case "GetLCPresentation", "ListLCPresentations", "GetLCPresentationHistory", "VerifyCommercialInvoiceHash", "GetSettlement", "GetSettlementByOrder", "VerifySettlementHash", "GetSettlementEligibility":
		return party
	}
	return false
}

type PresentationQuery struct {
	OrderID        string `json:"order_id"`
	PresentationID string `json:"presentation_id,omitempty"`
	SettlementID   string `json:"settlement_id,omitempty"`
	StartRevision  int64  `json:"start_revision,omitempty"`
	Cursor         string `json:"cursor,omitempty"`
	Limit          int64  `json:"limit,omitempty"`
	FileHash       string `json:"file_hash,omitempty"`
	DataHash       string `json:"data_hash,omitempty"`
}

func (m *Manager) PresentationRead(ctx context.Context, role, method string, q PresentationQuery) (json.RawMessage, error) {
	if !PresentationReader(role, method) || !validID(q.OrderID) || q.StartRevision < 0 || q.Limit < 0 || q.Limit > 100 {
		return nil, ErrProtocol
	}
	for _, v := range []string{q.PresentationID, q.SettlementID, q.Cursor} {
		if v != "" && !validID(v) {
			return nil, ErrProtocol
		}
	}
	if q.FileHash != "" && !txPattern.MatchString(q.FileHash) || q.DataHash != "" && !txPattern.MatchString(q.DataHash) || q.FileHash != "" && q.DataHash != "" {
		return nil, ErrProtocol
	}
	return m.orderRead(ctx, role, method, q)
}

type PresentationResult struct {
	OrderID          string `json:"order_id"`
	ContractVersion  int64  `json:"contract_version"`
	PresentationID   string `json:"presentation_id"`
	Status           string `json:"status"`
	Revision         int64  `json:"revision"`
	DataHash         string `json:"data_hash"`
	LCID             string `json:"lc_id"`
	LCVersion        int64  `json:"lc_version"`
	BLID             string `json:"bl_id"`
	BLVersion        int64  `json:"bl_version"`
	SnapshotHash     string `json:"snapshot_hash"`
	SettlementID     string `json:"settlement_id"`
	SettlementStatus string `json:"settlement_status"`
	SettlementHash   string `json:"settlement_hash"`
	RequestID        string `json:"request_id"`
	TxID             string `json:"tx_id"`
}
type PresentationDoc struct {
	Type            string `json:"document_type"`
	ID              string `json:"document_id"`
	Version         int64  `json:"document_version"`
	ContractVersion int64  `json:"contract_version"`
	EntityID        string `json:"entity_id"`
	EntityVersion   int64  `json:"entity_version"`
	EntityDataHash  string `json:"entity_data_hash"`
	DocumentFile
}
type PresentationInvoice struct {
	No              string `json:"invoice_no"`
	IssueDate       int64  `json:"issue_date"`
	OrderID         string `json:"order_id"`
	ContractVersion int64  `json:"contract_version"`
	ExporterID      string `json:"exporter_id"`
	ImporterID      string `json:"importer_id"`
	GoodsName       string `json:"goods_name"`
	Quantity        int64  `json:"quantity"`
	QuantityUnit    string `json:"quantity_unit"`
	Amount          int64  `json:"amount"`
	Currency        string `json:"currency"`
	DocumentFile
	DataHash string `json:"data_hash"`
}
type PresentationSnapshot struct {
	PresentationID   string               `json:"presentation_id"`
	OrderID          string               `json:"order_id"`
	ContractVersion  int64                `json:"contract_version"`
	ContractDataHash string               `json:"contract_data_hash"`
	LCID             string               `json:"lc_id"`
	LCVersion        int64                `json:"lc_version"`
	LCDataHash       string               `json:"lc_data_hash"`
	BLID             string               `json:"bl_id"`
	BLVersion        int64                `json:"bl_version"`
	BLDataHash       string               `json:"bl_data_hash"`
	ApplicantID      string               `json:"applicant_id"`
	ImporterID       string               `json:"importer_id"`
	BankID           string               `json:"bank_id"`
	Amount           int64                `json:"amount"`
	Currency         string               `json:"currency"`
	Documents        []PresentationDoc    `json:"documents"`
	Invoice          *PresentationInvoice `json:"invoice"`
	OnBoardDate      int64                `json:"on_board_date"`
	LatestShipmentAt int64                `json:"latest_shipment_at"`
	ExpiryAt         int64                `json:"expiry_at"`
	PresentationDays int64                `json:"presentation_days"`
	DeadlineAt       int64                `json:"deadline_at"`
	Remarks          string               `json:"remarks"`
	SubmittedAt      int64                `json:"submitted_at"`
	SubmitRevision   int64                `json:"submit_revision"`
	RequestID        string               `json:"request_id"`
	TxID             string               `json:"tx_id"`
	DataHash         string               `json:"data_hash"`
}
type SettlementReceipt struct {
	SettlementID     string `json:"settlement_id"`
	PresentationID   string `json:"presentation_id"`
	PresentationHash string `json:"presentation_hash"`
	OrderID          string `json:"order_id"`
	ContractVersion  int64  `json:"contract_version"`
	ContractDataHash string `json:"contract_data_hash"`
	LCID             string `json:"lc_id"`
	LCVersion        int64  `json:"lc_version"`
	LCDataHash       string `json:"lc_data_hash"`
	BLID             string `json:"bl_id"`
	BLVersion        int64  `json:"bl_version"`
	BLDataHash       string `json:"bl_data_hash"`
	PayerID          string `json:"payer_id"`
	PayeeID          string `json:"payee_id"`
	ApplicantID      string `json:"applicant_id"`
	Amount           int64  `json:"amount"`
	Currency         string `json:"currency"`
	Mode             string `json:"mode"`
	Status           string `json:"status"`
	ReviewerID       string `json:"reviewer_id"`
	ReviewReason     string `json:"review_reason"`
	ReviewedAt       int64  `json:"reviewed_at"`
	SettledAt        int64  `json:"settled_at"`
	RequestID        string `json:"request_id"`
	TxID             string `json:"tx_id"`
	DataHash         string `json:"data_hash"`
}
type PresentationRecord struct {
	PresentationID  string               `json:"presentation_id"`
	OrderID         string               `json:"order_id"`
	ContractVersion int64                `json:"contract_version"`
	LCID            string               `json:"lc_id"`
	LCVersion       int64                `json:"lc_version"`
	LCBasisHash     string               `json:"lc_basis_hash"`
	BLID            string               `json:"bl_id"`
	BLVersion       int64                `json:"bl_version"`
	BLBasisHash     string               `json:"bl_basis_hash"`
	ApplicantID     string               `json:"applicant_id"`
	ImporterID      string               `json:"importer_id"`
	BankID          string               `json:"bank_id"`
	Documents       []PresentationDoc    `json:"documents"`
	Invoice         *PresentationInvoice `json:"invoice"`
	SnapshotHash    string               `json:"snapshot_hash"`
	Status          string               `json:"status"`
	Revision        int64                `json:"revision"`
	SettlementID    string               `json:"settlement_id"`
	Remarks         string               `json:"remarks"`
	CreatedAt       int64                `json:"created_at"`
	UpdatedAt       int64                `json:"updated_at"`
	SubmittedAt     int64                `json:"submitted_at"`
	ReviewerID      string               `json:"reviewer_id"`
	ReviewReason    string               `json:"review_reason"`
	ReviewedAt      int64                `json:"reviewed_at"`
	WithdrawReason  string               `json:"withdraw_reason"`
	WithdrawnAt     int64                `json:"withdrawn_at"`
}
type PresentationDetail struct {
	Presentation PresentationRecord    `json:"presentation"`
	Snapshot     *PresentationSnapshot `json:"snapshot"`
}
type PresentationEvent struct {
	PresentationID  string `json:"presentation_id"`
	OrderID         string `json:"order_id"`
	ContractVersion int64  `json:"contract_version"`
	Revision        int64  `json:"revision"`
	Action          string `json:"action"`
	OldStatus       string `json:"old_status"`
	NewStatus       string `json:"new_status"`
	NewDataHash     string `json:"new_data_hash"`
	LCVersion       int64  `json:"new_lc_version"`
	LCDataHash      string `json:"new_lc_basis_hash"`
	BLVersion       int64  `json:"new_bl_version"`
	BLDataHash      string `json:"new_bl_basis_hash"`
	SnapshotHash    string `json:"snapshot_hash"`
	SettlementID    string `json:"settlement_id"`
	SettlementHash  string `json:"settlement_hash"`
	OperatorID      string `json:"operator_id"`
	OperatorRole    string `json:"operator_role"`
	RequestID       string `json:"request_id"`
	TxID            string `json:"tx_id"`
	Timestamp       int64  `json:"timestamp"`
	Reason          string `json:"reason"`
}

func presentationHash(v any) string {
	b, e := json.Marshal(v)
	if e != nil {
		return ""
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func ValidPresentationInvoice(i *PresentationInvoice) bool {
	if i == nil {
		return true
	}
	v := *i
	v.DataHash = ""
	return txPattern.MatchString(i.DataHash) && presentationHash(v) == i.DataHash && txPattern.MatchString(i.Hash) && i.URI == "commercial_invoices/"+i.Hash+".pdf" && i.Name != ""
}
func ParsePresentation(raw []byte, q PresentationQuery) (PresentationDetail, error) {
	var d PresentationDetail
	if json.Unmarshal(raw, &d) != nil || d.Presentation.OrderID != q.OrderID || d.Presentation.PresentationID != q.PresentationID || d.Presentation.Revision < 1 || !ValidPresentationInvoice(d.Presentation.Invoice) {
		return d, ErrProtocol
	}
	p := d.Presentation
	if p.ContractVersion < 1 || !validID(p.LCID) || p.LCVersion < 1 || !validID(p.BLID) || p.BLVersion < 1 || !validID(p.ApplicantID) || !validID(p.ImporterID) || !validID(p.BankID) || p.Documents == nil {
		return d, ErrUnconfirmed
	}
	if p.Invoice != nil && (p.Invoice.OrderID != p.OrderID || p.Invoice.ContractVersion != p.ContractVersion || p.Invoice.ExporterID != p.ApplicantID || p.Invoice.ImporterID != p.ImporterID || p.Invoice.Amount <= 0 || p.Invoice.Quantity <= 0) {
		return d, ErrUnconfirmed
	}
	if d.Snapshot != nil {
		s := *d.Snapshot
		h := s.DataHash
		s.DataHash = ""
		if h != p.SnapshotHash || !txPattern.MatchString(h) || presentationHash(s) != h || s.OrderID != p.OrderID || s.PresentationID != p.PresentationID || s.ContractVersion != p.ContractVersion || s.LCID != p.LCID || s.LCVersion != p.LCVersion || s.LCDataHash != p.LCBasisHash || s.BLID != p.BLID || s.BLVersion != p.BLVersion || s.BLDataHash != p.BLBasisHash || s.ApplicantID != p.ApplicantID || s.ImporterID != p.ImporterID || s.BankID != p.BankID || s.Amount <= 0 || s.Currency == "" || (s.Invoice != nil && (s.Invoice.Amount != s.Amount || s.Invoice.Currency != s.Currency)) || s.SubmittedAt != p.SubmittedAt || s.SubmitRevision < 2 || s.SubmitRevision > p.Revision || !ValidPresentationInvoice(s.Invoice) || presentationHash(s.Invoice) != presentationHash(p.Invoice) || presentationHash(s.Documents) != presentationHash(p.Documents) {
			return d, ErrUnconfirmed
		}
	} else if p.SnapshotHash != "" || p.SubmittedAt != 0 {
		return d, ErrUnconfirmed
	}
	return d, nil
}
func presentationResultMatch(c Command, tx string, raw []byte) (PresentationResult, error) {
	var r PresentationResult
	var p struct {
		ID         string `json:"presentation_id"`
		Contract   int64  `json:"contract_version"`
		Expected   int64  `json:"expected_revision"`
		Settlement string `json:"settlement_id"`
		LCID       string `json:"lc_id"`
		LCVersion  int64  `json:"lc_version"`
		BLID       string `json:"bl_id"`
		BLVersion  int64  `json:"bl_version"`
	}
	if json.Unmarshal(c.Payload, &p) != nil || json.Unmarshal(raw, &r) != nil || r.OrderID != c.BusinessID || r.RequestID != c.RequestID || r.TxID != tx || r.PresentationID != p.ID || !validID(r.PresentationID) || r.ContractVersion != p.Contract || p.Contract < 1 || !txPattern.MatchString(r.DataHash) || !validID(r.LCID) || !validID(r.BLID) || r.LCVersion < 1 || r.BLVersion < 1 {
		return r, ErrUnconfirmed
	}
	expected := p.Expected + 1
	if c.Method == "CreateLCPresentation" {
		expected = 1
	}
	want := map[string]string{"CreateLCPresentation": "DRAFT", "UpdateLCPresentationDraft": "DRAFT", "SubmitLCPresentation": "PENDING_REVIEW", "WithdrawLCPresentation": "WITHDRAWN", "RejectLCPresentation": "REJECTED", "ApproveLCPresentation": "APPROVED"}[c.Method]
	if want == "" || r.Status != want || r.Revision != expected || r.Revision < 1 {
		return r, ErrUnconfirmed
	}
	if c.Method == "CreateLCPresentation" || c.Method == "UpdateLCPresentationDraft" {
		if r.LCID != p.LCID || r.LCVersion != p.LCVersion || r.BLID != p.BLID || r.BLVersion != p.BLVersion || r.SnapshotHash != "" {
			return r, ErrUnconfirmed
		}
	}
	if (c.Method == "SubmitLCPresentation" || c.Method == "RejectLCPresentation" || c.Method == "ApproveLCPresentation") && !txPattern.MatchString(r.SnapshotHash) {
		return r, ErrUnconfirmed
	}
	if c.Method == "ApproveLCPresentation" {
		if r.SettlementID != p.Settlement || !validID(r.SettlementID) || r.SettlementStatus != "SETTLED" || !txPattern.MatchString(r.SettlementHash) {
			return r, ErrUnconfirmed
		}
	} else if r.SettlementID != "" || r.SettlementHash != "" || r.SettlementStatus != "" {
		return r, ErrUnconfirmed
	}
	return r, nil
}
func PresentationHistoryMatch(raw []byte, c Command, r PresentationResult, actor, role string) (PresentationEvent, error) {
	var p struct {
		Items []PresentationEvent `json:"items"`
	}
	var h PresentationEvent
	if json.Unmarshal(raw, &p) != nil || len(p.Items) != 1 {
		return h, ErrUnconfirmed
	}
	h = p.Items[0]
	var input struct {
		Reason string `json:"reason"`
	}
	if json.Unmarshal(c.Payload, &input) != nil || h.Reason != input.Reason {
		return h, ErrUnconfirmed
	}
	if (c.Method == "CreateLCPresentation" && h.OldStatus != "") || ((c.Method == "SubmitLCPresentation" || c.Method == "UpdateLCPresentationDraft") && h.OldStatus != "DRAFT") || ((c.Method == "ApproveLCPresentation" || c.Method == "RejectLCPresentation") && h.OldStatus != "PENDING_REVIEW") || (c.Method == "WithdrawLCPresentation" && h.OldStatus != "DRAFT" && h.OldStatus != "PENDING_REVIEW") {
		return h, ErrUnconfirmed
	}
	if h.PresentationID != r.PresentationID || h.OrderID != r.OrderID || h.ContractVersion != r.ContractVersion || h.Revision != r.Revision || h.Action != c.Method || h.NewStatus != r.Status || h.NewDataHash != r.DataHash || h.LCVersion != r.LCVersion || h.BLVersion != r.BLVersion || !txPattern.MatchString(h.LCDataHash) || !txPattern.MatchString(h.BLDataHash) || h.SnapshotHash != r.SnapshotHash || h.SettlementID != r.SettlementID || h.SettlementHash != r.SettlementHash || h.OperatorID != actor || h.OperatorRole != role || h.RequestID != r.RequestID || h.TxID != r.TxID || h.Timestamp <= 0 {
		return h, ErrUnconfirmed
	}
	return h, nil
}
func verifyPresentationSettlement(raw []byte, r PresentationResult, s *PresentationSnapshot, actor string, at int64) error {
	var v SettlementReceipt
	if s == nil || json.Unmarshal(raw, &v) != nil {
		return ErrUnconfirmed
	}
	h := v.DataHash
	v.DataHash = ""
	if presentationHash(v) != h || h != r.SettlementHash || v.SettlementID != r.SettlementID || v.PresentationID != r.PresentationID || v.PresentationHash != s.DataHash || v.OrderID != r.OrderID || v.ContractVersion != r.ContractVersion || v.ContractDataHash != s.ContractDataHash || v.LCID != s.LCID || v.LCVersion != s.LCVersion || v.LCDataHash != s.LCDataHash || v.BLID != s.BLID || v.BLVersion != s.BLVersion || v.BLDataHash != s.BLDataHash || v.Amount != s.Amount || v.Currency != s.Currency || v.PayerID != s.BankID || v.PayerID != actor || v.PayeeID != s.ApplicantID || v.ApplicantID != s.ImporterID || v.ReviewerID != actor || v.Mode != "SIMULATED" || v.Status != "SETTLED" || v.TxID != r.TxID || v.RequestID != r.RequestID || v.SettledAt != at || v.ReviewedAt != at || at < s.SubmittedAt {
		return ErrUnconfirmed
	}
	return nil
}
func (g *Transactions) verifyPresentation(ctx context.Context, role, tx string, c Command) (Evidence, error) {
	var out Evidence
	if !txPattern.MatchString(tx) || !c.Valid(role) {
		return out, ErrProtocol
	}
	_, e := g.manager.use(ctx, role, func(t Transport, a Caller) (json.RawMessage, error) {
		x, ok := t.(ledgerTransport)
		if !ok {
			return nil, ErrTransport
		}
		rec, e := x.committedOrder(c.Method, tx, c.Payload, a.Org)
		if e != nil || rec.TxID != tx || !rec.HasContract {
			return nil, ErrUnconfirmed
		}
		if rec.Code != 0 || rec.ContractCode != 0 {
			if !errorCode.Match(rec.Result) || len(rec.Result) > 128 {
				return nil, ErrUnconfirmed
			}
			out = Evidence{TxID: tx, Outcome: "REJECTED", ErrorCode: string(rec.Result)}
			return nil, nil
		}
		r, e := presentationResultMatch(c, tx, rec.Result)
		if e != nil {
			return nil, e
		}
		query := func(method string, q PresentationQuery) (json.RawMessage, error) {
			p, _ := json.Marshal(q)
			return run(t, method, map[string][]byte{"data": p})
		}
		q := PresentationQuery{OrderID: r.OrderID, PresentationID: r.PresentationID, StartRevision: r.Revision, Limit: 1}
		raw, e := query("GetLCPresentationHistory", q)
		if e != nil {
			return nil, ErrUnconfirmed
		}
		h, e := PresentationHistoryMatch(raw, c, r, a.Identity.ID, a.Identity.Role)
		if e != nil {
			return nil, e
		}
		raw, e = query("GetLCPresentation", q)
		if e != nil {
			return nil, ErrUnconfirmed
		}
		d, e := ParsePresentation(raw, q)
		if e != nil || d.Presentation.Revision < r.Revision {
			return nil, ErrUnconfirmed
		}
		if d.Presentation.Revision == r.Revision && presentationHash(d.Presentation) != r.DataHash {
			return nil, ErrUnconfirmed
		}
		if c.Method == "SubmitLCPresentation" || c.Method == "ApproveLCPresentation" || r.SnapshotHash != "" {
			s := d.Snapshot
			if s == nil || s.DataHash != r.SnapshotHash || s.LCDataHash != h.LCDataHash || s.BLDataHash != h.BLDataHash {
				return nil, ErrUnconfirmed
			}
			if c.Method == "SubmitLCPresentation" && (s.TxID != tx || s.RequestID != r.RequestID || s.SubmitRevision != r.Revision || s.SubmittedAt != h.Timestamp) {
				return nil, ErrUnconfirmed
			}
			if c.Method == "ApproveLCPresentation" {
				q.SettlementID = r.SettlementID
				v, e := query("GetSettlement", q)
				if e != nil || verifyPresentationSettlement(v, r, s, a.Identity.ID, h.Timestamp) != nil {
					return nil, ErrUnconfirmed
				}
			}
		}
		out = Evidence{TxID: tx, Outcome: "SUCCESS", Result: bytes.Clone(rec.Result)}
		return nil, nil
	})
	return out, e
}
