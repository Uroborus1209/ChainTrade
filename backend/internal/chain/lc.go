package chain

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
)

var lcMethods = map[string]string{"CreateLCApplication": "importer", "UpdateLCApplicationDraft": "importer", "SubmitLCApplication": "importer", "WithdrawLCApplication": "importer", "RejectLCApplication": "bank", "ApproveLCApplication": "bank", "AcceptLC": "exporter", "ObjectLC": "exporter", "ProposeLCAmendment": "importer", "ApproveLCAmendment": "bank", "RejectLCAmendment": "bank", "AcceptLCAmendment": "exporter", "RejectLCAmendmentByBeneficiary": "exporter"}

func IsLCMethod(m string) bool            { _, ok := lcMethods[m]; return ok }
func AllowedLCMethod(role, m string) bool { r, ok := lcMethods[m]; return ok && r == role }
func LCReader(role string) bool           { return role == "exporter" || role == "importer" || role == "bank" }

type LCQuery struct {
	OrderID       string `json:"order_id"`
	LCID          string `json:"lc_id,omitempty"`
	ApplicationID string `json:"application_id,omitempty"`
	AmendmentID   string `json:"amendment_id,omitempty"`
	Version       int64  `json:"version,omitempty"`
	StartVersion  int64  `json:"start_version,omitempty"`
	StartRevision int64  `json:"start_revision,omitempty"`
	Limit         int64  `json:"limit,omitempty"`
	Cursor        string `json:"cursor,omitempty"`
	FileHash      string `json:"file_hash,omitempty"`
	DataHash      string `json:"data_hash,omitempty"`
}

func (m *Manager) LCRead(ctx context.Context, role, method string, q LCQuery) (json.RawMessage, error) {
	if !LCReader(role) || !validID(q.OrderID) {
		return nil, ErrProtocol
	}
	switch method {
	case "GetLCApplication", "GetLCApplicationHistory", "ListLCApplications", "GetLC", "GetLCByOrder", "GetLCVersion", "ListLCVersions", "GetLCAmendment", "ListLCAmendments", "GetLCHistory", "VerifyLCFileHash", "VerifyLCVersionHash":
	default:
		return nil, ErrProtocol
	}
	for _, id := range []string{q.LCID, q.ApplicationID, q.AmendmentID, q.Cursor} {
		if id != "" && !validID(id) {
			return nil, ErrProtocol
		}
	}
	if q.Version < 0 || q.StartVersion < 0 || q.StartRevision < 0 || q.Limit < 0 || q.Limit > 100 {
		return nil, ErrProtocol
	}
	return m.orderRead(ctx, role, method, q)
}

type LCResult struct {
	OrderID             string `json:"order_id"`
	ContractVersion     int64  `json:"contract_version"`
	ApplicationID       string `json:"application_id"`
	ApplicationStatus   string `json:"application_status"`
	ApplicationRevision int64  `json:"application_revision"`
	LCID                string `json:"lc_id"`
	LCStatus            string `json:"lc_status"`
	LCVersion           int64  `json:"lc_version"`
	LCRevision          int64  `json:"lc_revision"`
	BeneficiaryStatus   string `json:"beneficiary_status"`
	AmendmentID         string `json:"amendment_id"`
	AmendmentStatus     string `json:"amendment_status"`
	AmendmentRevision   int64  `json:"amendment_revision"`
	RequestID           string `json:"request_id"`
	TxID                string `json:"tx_id"`
}
type LCEvent struct {
	OrderID       string `json:"order_id"`
	ApplicationID string `json:"application_id"`
	LCID          string `json:"lc_id"`
	AmendmentID   string `json:"amendment_id"`
	Revision      int64  `json:"revision"`
	NewVersion    int64  `json:"new_version"`
	Action        string `json:"action"`
	Operator      string `json:"operator_id"`
	Role          string `json:"operator_role"`
	RequestID     string `json:"request_id"`
	TxID          string `json:"tx_id"`
	Status        string `json:"new_status"`
	DataHash      string `json:"new_data_hash"`
	At            int64  `json:"timestamp"`
}
type LCVersion struct {
	LCID            string `json:"lc_id"`
	OrderID         string `json:"order_id"`
	Version         int64  `json:"version"`
	ContractVersion int64  `json:"contract_version"`
	DataHash        string `json:"data_hash"`
	TxID            string `json:"tx_id"`
	AmendmentID     string `json:"amendment_id"`
	DocumentFile
}
type LCAmendment struct {
	ID          string       `json:"amendment_id"`
	OrderID     string       `json:"order_id"`
	LCID        string       `json:"lc_id"`
	Revision    int64        `json:"revision"`
	BaseVersion int64        `json:"base_version"`
	NewVersion  int64        `json:"new_version"`
	File        DocumentFile `json:"proposed_file"`
	BankAt      int64        `json:"bank_reviewed_at"`
}

func ParseLCVersion(raw []byte, q LCQuery) (LCVersion, error) {
	var p struct {
		Version LCVersion `json:"version"`
	}
	v := p.Version
	if json.Unmarshal(raw, &p) != nil {
		return v, ErrProtocol
	}
	v = p.Version
	if v.LCID != q.LCID || v.OrderID != q.OrderID || v.Version != q.Version || v.ContractVersion < 1 || !txPattern.MatchString(v.DataHash) {
		return v, ErrProtocol
	}
	return v, nil
}
func ParseLCAmendment(raw []byte, q LCQuery) (LCAmendment, error) {
	var a LCAmendment
	if json.Unmarshal(raw, &a) != nil || a.ID != q.AmendmentID || a.LCID != q.LCID || a.OrderID != q.OrderID || a.Revision < 1 {
		return a, ErrProtocol
	}
	return a, nil
}
func lcEvent(raw []byte, c Command, r LCResult, actor, role string, application bool) (LCEvent, error) {
	var p struct {
		Items []LCEvent `json:"items"`
	}
	if json.Unmarshal(raw, &p) != nil || len(p.Items) != 1 {
		return LCEvent{}, ErrUnconfirmed
	}
	h := p.Items[0]
	action, status, rev := c.Method, r.ApplicationStatus, r.ApplicationRevision
	if !application {
		rev = r.LCRevision
		status = r.AmendmentStatus
		if c.Method == "ApproveLCApplication" {
			action = "OPEN_LC"
			status = "ISSUED"
		} else if c.Method == "AcceptLC" || c.Method == "ObjectLC" {
			status = r.BeneficiaryStatus
		}
		if h.LCID != r.LCID || h.AmendmentID != r.AmendmentID || h.NewVersion != r.LCVersion || !txPattern.MatchString(h.DataHash) {
			return h, ErrUnconfirmed
		}
	}
	if h.OrderID != r.OrderID || h.ApplicationID != r.ApplicationID || h.Action != action || h.Status != status || h.Revision != rev || h.Operator != actor || h.Role != strings.ToUpper(role) || h.RequestID != c.RequestID || h.TxID != r.TxID || h.At <= 0 {
		return h, ErrUnconfirmed
	}
	return h, nil
}
func lcResult(c Command, tx string, raw []byte) (LCResult, error) {
	var r LCResult
	var p struct {
		App      string `json:"application_id"`
		LC       string `json:"lc_id"`
		Amend    string `json:"amendment_id"`
		CV       int64  `json:"contract_version"`
		Rev      int64  `json:"expected_revision"`
		AppRev   int64  `json:"expected_application_revision"`
		AmendRev int64  `json:"expected_amendment_revision"`
	}
	if json.Unmarshal(raw, &r) != nil || json.Unmarshal(c.Payload, &p) != nil || r.OrderID != c.BusinessID || r.RequestID != c.RequestID || r.TxID != tx || !validID(r.ApplicationID) || r.ApplicationRevision < 1 || r.ContractVersion < 1 {
		return r, ErrUnconfirmed
	}
	app := strings.Contains(c.Method, "LCApplication")
	if app {
		want := map[string]string{"CreateLCApplication": "DRAFT", "UpdateLCApplicationDraft": "DRAFT", "SubmitLCApplication": "PENDING_REVIEW", "WithdrawLCApplication": "WITHDRAWN", "RejectLCApplication": "REJECTED", "ApproveLCApplication": "APPROVED"}[c.Method]
		rev := p.Rev + 1
		if c.Method == "CreateLCApplication" {
			rev = 1
			if p.CV != r.ContractVersion {
				return r, ErrUnconfirmed
			}
		}
		if c.Method == "ApproveLCApplication" {
			rev = p.AppRev + 1
		}
		if r.ApplicationID != p.App || r.ApplicationStatus != want || r.ApplicationRevision != rev {
			return r, ErrUnconfirmed
		}
		if c.Method != "ApproveLCApplication" {
			if r.LCID != "" || r.LCRevision != 0 || r.LCVersion != 0 {
				return r, ErrUnconfirmed
			}
			return r, nil
		}
	}
	if !validID(r.LCID) || r.LCID != p.LC || r.LCStatus != "ISSUED" || r.LCVersion < 1 || r.ApplicationStatus != "APPROVED" {
		return r, ErrUnconfirmed
	}
	if c.Method == "ApproveLCApplication" {
		if r.LCRevision != 1 || r.LCVersion != 1 || r.BeneficiaryStatus != "PENDING" {
			return r, ErrUnconfirmed
		}
	} else if p.Rev < 1 || r.LCRevision != p.Rev+1 {
		return r, ErrUnconfirmed
	}
	if strings.Contains(c.Method, "LCAmendment") {
		want := map[string]string{"ProposeLCAmendment": "PENDING_BANK_REVIEW", "ApproveLCAmendment": "PENDING_BENEFICIARY", "RejectLCAmendment": "BANK_REJECTED", "AcceptLCAmendment": "ACCEPTED", "RejectLCAmendmentByBeneficiary": "BENEFICIARY_REJECTED"}[c.Method]
		ar := p.AmendRev + 1
		if c.Method == "ProposeLCAmendment" {
			ar = 1
		}
		if !validID(r.AmendmentID) || r.AmendmentID != p.Amend || r.AmendmentStatus != want || r.AmendmentRevision != ar {
			return r, ErrUnconfirmed
		}
	} else if r.AmendmentID != "" || r.AmendmentRevision != 0 {
		return r, ErrUnconfirmed
	}
	if c.Method == "AcceptLC" && r.BeneficiaryStatus != "ACCEPTED" || c.Method == "ObjectLC" && r.BeneficiaryStatus != "OBJECTED" || c.Method == "AcceptLCAmendment" && (r.BeneficiaryStatus != "ACCEPTED" || r.LCVersion < 2) {
		return r, ErrUnconfirmed
	}
	return r, nil
}
func (g *Transactions) verifyLC(ctx context.Context, role, tx string, c Command) (Evidence, error) {
	var out Evidence
	if !txPattern.MatchString(tx) || !c.Valid(role) {
		return out, ErrProtocol
	}
	_, e := g.manager.use(ctx, role, func(t Transport, a Caller) (json.RawMessage, error) {
		x, ok := t.(ledgerTransport)
		if !ok {
			return nil, ErrTransport
		}
		rec, err := x.committedOrder(c.Method, tx, c.Payload, a.Org)
		if err != nil || rec.TxID != tx || !rec.HasContract {
			return nil, ErrUnconfirmed
		}
		if rec.Code != 0 || rec.ContractCode != 0 {
			if !errorCode.Match(rec.Result) || len(rec.Result) > 128 {
				return nil, ErrUnconfirmed
			}
			out = Evidence{TxID: tx, Outcome: "REJECTED", ErrorCode: string(rec.Result)}
			return nil, nil
		}
		r, err := lcResult(c, tx, rec.Result)
		if err != nil {
			return nil, err
		}
		query := func(method string, q LCQuery) (json.RawMessage, error) {
			p, _ := json.Marshal(q)
			return run(t, method, map[string][]byte{"data": p})
		}
		q := LCQuery{OrderID: r.OrderID, ApplicationID: r.ApplicationID, LCID: r.LCID, AmendmentID: r.AmendmentID, Limit: 1}
		if strings.Contains(c.Method, "LCApplication") {
			q.StartRevision = r.ApplicationRevision
			raw, e := query("GetLCApplicationHistory", q)
			if e != nil {
				return nil, ErrUnconfirmed
			}
			if _, e = lcEvent(raw, c, r, a.Identity.ID, role, true); e != nil {
				return nil, e
			}
		}
		if r.LCID != "" {
			q.StartRevision = r.LCRevision
			raw, e := query("GetLCHistory", q)
			if e != nil {
				return nil, ErrUnconfirmed
			}
			h, e := lcEvent(raw, c, r, a.Identity.ID, role, false)
			if e != nil {
				return nil, e
			}
			q.Version = r.LCVersion
			raw, e = query("GetLCVersion", q)
			if e != nil {
				return nil, ErrUnconfirmed
			}
			v, e := ParseLCVersion(raw, q)
			if e != nil || v.DataHash != h.DataHash || v.ContractVersion != r.ContractVersion {
				return nil, ErrUnconfirmed
			}
			if c.Method == "ApproveLCApplication" || c.Method == "AcceptLCAmendment" {
				if v.TxID != tx || v.AmendmentID != r.AmendmentID {
					return nil, ErrUnconfirmed
				}
				if c.Method == "ApproveLCApplication" {
					var f DocumentFile
					if json.Unmarshal(c.Payload, &f) != nil || v.DocumentFile != f {
						return nil, ErrUnconfirmed
					}
				}
			}
			if c.Method == "ApproveLCAmendment" {
				raw, e = query("GetLCAmendment", q)
				if e != nil {
					return nil, ErrUnconfirmed
				}
				am, e := ParseLCAmendment(raw, q)
				var f DocumentFile
				if e != nil || json.Unmarshal(c.Payload, &f) != nil || am.File != f || am.BankAt != h.At {
					return nil, ErrUnconfirmed
				}
			}
		}
		out = Evidence{TxID: tx, Outcome: "SUCCESS", Result: bytes.Clone(rec.Result)}
		return nil, nil
	})
	return out, e
}
