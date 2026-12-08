package chain

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
)

var customsMethods = map[string]string{"CreateCustomsApplication": "importer", "UpdateCustomsApplicationDraft": "importer", "SubmitCustomsApplication": "importer", "WithdrawCustomsApplication": "importer", "ApproveCustomsApplication": "customs", "RejectCustomsApplication": "customs", "ReleaseCustoms": "customs"}

func IsCustomsMethod(m string) bool { _, ok := customsMethods[m]; return ok }
func AllowedCustomsMethod(role, m string) bool {
	return IsCustomsMethod(m) && customsMethods[m] == role
}
func CustomsReader(role, m string) bool {
	party := BLReader(role)
	switch m {
	case "ListCustomsApplications", "ListCustomsVersions", "GetCustomsHistory", "GetTradeFulfillmentStatus":
		return party
	case "GetCustomsApplication", "GetCustomsDeclaration", "GetCustomsByOrder", "GetCustomsVersion", "VerifyCustomsHash", "GetCustomsRelease":
		return party || role == "customs"
	}
	return false
}

type CustomsQuery struct {
	OrderID         string `json:"order_id"`
	DeclarationID   string `json:"declaration_id,omitempty"`
	ApplicationID   string `json:"application_id,omitempty"`
	ReleaseID       string `json:"release_id,omitempty"`
	ContractVersion int64  `json:"contract_version,omitempty"`
	Version         int64  `json:"version,omitempty"`
	StartRevision   int64  `json:"start_revision,omitempty"`
	StartVersion    int64  `json:"start_version,omitempty"`
	Limit           int64  `json:"limit,omitempty"`
	Cursor          string `json:"cursor,omitempty"`
	FileHash        string `json:"file_hash,omitempty"`
	DataHash        string `json:"data_hash,omitempty"`
}

func (m *Manager) CustomsRead(ctx context.Context, role, method string, q CustomsQuery) (json.RawMessage, error) {
	if !CustomsReader(role, method) || !validID(q.OrderID) || q.ContractVersion < 0 || q.Version < 0 || q.StartRevision < 0 || q.StartVersion < 0 || q.Limit < 0 || q.Limit > 100 {
		return nil, ErrProtocol
	}
	for _, v := range []string{q.DeclarationID, q.ApplicationID, q.ReleaseID, q.Cursor} {
		if v != "" && !validID(v) {
			return nil, ErrProtocol
		}
	}
	if q.FileHash != "" && !txPattern.MatchString(q.FileHash) || q.DataHash != "" && !txPattern.MatchString(q.DataHash) || q.FileHash != "" && q.DataHash != "" {
		return nil, ErrProtocol
	}
	return m.orderRead(ctx, role, method, q)
}

type CustomsResult struct {
	InspectionOriginResult
	ReleaseID string `json:"release_id"`
}
type customsRequest struct {
	ApplicationID           string `json:"application_id"`
	DeclarationID           string `json:"declaration_id"`
	CustomsID               string `json:"customs_id"`
	DocumentID              string `json:"document_id"`
	ReleaseID               string `json:"release_id"`
	ContractVersion         int64  `json:"contract_version"`
	BaseVersion             int64  `json:"base_version"`
	ExpectedRevision        int64  `json:"expected_revision"`
	ExpectedCustomsRevision int64  `json:"expected_customs_revision"`
	Reason                  string `json:"reason"`
	ReleasePlace            string `json:"release_place"`
	DocumentFile
}
type CustomsFile struct {
	OrderID         string `json:"order_id"`
	DeclarationID   string `json:"declaration_id"`
	ApplicationID   string `json:"application_id"`
	CustomsID       string `json:"customs_id"`
	ReviewerID      string `json:"reviewer_id"`
	ApplicantID     string `json:"applicant_id"`
	ImporterID      string `json:"importer_id"`
	Status          string `json:"status"`
	DocumentID      string `json:"document_id"`
	ContractVersion int64  `json:"contract_version"`
	Revision        int64  `json:"revision"`
	Version         int64  `json:"version"`
	ApprovedVersion int64  `json:"approved_version"`
	DocumentVersion int64  `json:"document_version"`
	DataHash        string `json:"data_hash"`
	TxID            string `json:"tx_id"`
	CreatedAt       int64  `json:"created_at"`
	ApprovedAt      int64  `json:"approved_at"`
	DocumentFile
	File      *DocumentFile `json:"file"`
	Authority struct {
		IdentityID    string `json:"identity_id"`
		Scope         string `json:"scope"`
		GrantRevision int64  `json:"grant_revision"`
	} `json:"authority"`
}

func validCustomsFile(f DocumentFile) bool {
	return txPattern.MatchString(f.Hash) && f.URI == "customs_declarations/"+f.Hash+".pdf" && f.Name != ""
}
func ParseCustomsFile(raw []byte, q CustomsQuery) (CustomsFile, error) {
	var f CustomsFile
	if q.Version > 0 {
		var w struct {
			Version json.RawMessage `json:"version"`
		}
		if json.Unmarshal(raw, &w) != nil {
			return f, ErrProtocol
		}
		if len(w.Version) > 0 && w.Version[0] == '{' {
			raw = w.Version
		}
	}
	if json.Unmarshal(raw, &f) != nil || f.OrderID != q.OrderID || f.ContractVersion < 1 || !validID(f.DeclarationID) {
		return f, ErrProtocol
	}
	if q.Version > 0 {
		if f.Version != q.Version || f.DeclarationID != q.DeclarationID || !txPattern.MatchString(f.DataHash) {
			return f, ErrProtocol
		}
	} else if q.ApplicationID == "" || f.ApplicationID != q.ApplicationID || f.Revision < 1 {
		return f, ErrProtocol
	}
	if f.File != nil {
		if f.DocumentFile != (DocumentFile{}) && f.DocumentFile != *f.File {
			return f, ErrProtocol
		}
		f.DocumentFile = *f.File
	}
	if !validCustomsFile(f.DocumentFile) {
		return f, ErrProtocol
	}
	return f, nil
}
func customsExpected(m string) string {
	switch m {
	case "CreateCustomsApplication", "UpdateCustomsApplicationDraft":
		return "DRAFT"
	case "SubmitCustomsApplication":
		return "PENDING_REVIEW"
	case "WithdrawCustomsApplication":
		return "WITHDRAWN"
	case "RejectCustomsApplication":
		return "REJECTED"
	case "ApproveCustomsApplication":
		return "APPROVED"
	}
	return ""
}

// checkCustoms：校验业务数据及状态管理
func checkCustoms(c Command, tx, actor, role string, raw []byte, query func(string, any) (json.RawMessage, error)) (int64, error) {
	var r CustomsResult
	var p customsRequest
	if !txPattern.MatchString(tx) || !validID(actor) || !c.Valid(strings.ToLower(role)) || json.Unmarshal(raw, &r) != nil || json.Unmarshal(c.Payload, &p) != nil || r.OrderID != c.BusinessID || r.RequestID != c.RequestID || r.TxID != tx || r.ContractVersion < 1 || r.EntityType != "CUSTOMS" || !validID(r.EntityID) || r.ReportID != "" || r.ReportDataHash != "" || r.BLID != "" || r.ShipmentID != "" {
		return 0, ErrUnconfirmed
	}
	check := func(q CustomsQuery, kind, id, status, hash, related string, rev, version int64) (tradeEntityEvent, error) {
		var page struct {
			Items []tradeEntityEvent `json:"items"`
		}
		v, e := query("GetCustomsHistory", q)
		if e != nil || json.Unmarshal(v, &page) != nil || len(page.Items) != 1 {
			return tradeEntityEvent{}, ErrUnconfirmed
		}
		h := page.Items[0]
		if h.EntityType != kind || h.EntityID != id || h.OrderID != r.OrderID || h.ContractVersion != r.ContractVersion || h.Action != c.Method || h.OperatorID != actor || h.OperatorRole != role || h.RequestID != c.RequestID || h.TxID != tx || h.Revision != rev || h.NewStatus != status || h.NewDataHash != hash || h.RelatedID != related || h.NewVersion != version || h.Reason != p.Reason || h.Timestamp <= 0 {
			return h, ErrUnconfirmed
		}
		return h, nil
	}
	if c.Method == "ReleaseCustoms" {
		if r.ApplicationID != "" || r.ApplicationStatus != "" || r.ApplicationRevision != 0 || r.ApplicationDataHash != "" || r.EntityID != p.DeclarationID || r.ReleaseID != p.ReleaseID || !validID(r.ReleaseID) || !validID(r.DocumentID) || r.Status != "RELEASED" || r.Version < 1 || r.Revision != r.Version+1 || r.Revision != p.ExpectedCustomsRevision+1 || !txPattern.MatchString(r.EntityDataHash) {
			return 0, ErrUnconfirmed
		}
		h, e := check(CustomsQuery{OrderID: r.OrderID, DeclarationID: r.EntityID, StartRevision: r.Revision, Limit: 1}, "CUSTOMS", r.EntityID, r.Status, r.EntityDataHash, r.ReleaseID, r.Revision, r.Version)
		if e != nil || h.OldStatus != "APPROVED" || h.OldVersion != r.Version || !txPattern.MatchString(h.OldDataHash) {
			return 0, ErrUnconfirmed
		}
		v, e := query("GetCustomsRelease", CustomsQuery{OrderID: r.OrderID, ReleaseID: r.ReleaseID})
		var rel struct {
			ReleaseID       string `json:"release_id"`
			OrderID         string `json:"order_id"`
			ContractVersion int64  `json:"contract_version"`
			CustomsID       string `json:"customs_id"`
			ReleasePlace    string `json:"release_place"`
			ReleaseReason   string `json:"release_reason"`
			ReleasedAt      int64  `json:"released_at"`
			DataHash        string `json:"data_hash"`
			RequestID       string `json:"request_id"`
			TxID            string `json:"tx_id"`
			DeclarationRef  struct {
				ID       string `json:"id"`
				Version  int64  `json:"version"`
				DataHash string `json:"data_hash"`
			} `json:"declaration_ref"`
			Authority struct {
				IdentityID    string `json:"identity_id"`
				Scope         string `json:"scope"`
				GrantRevision int64  `json:"grant_revision"`
			} `json:"authority"`
		}
		if e != nil || json.Unmarshal(v, &rel) != nil || rel.OrderID != r.OrderID || rel.ContractVersion != r.ContractVersion || rel.ReleaseID != r.ReleaseID || rel.CustomsID != actor || rel.ReleasePlace != p.ReleasePlace || rel.ReleaseReason != p.Reason || rel.ReleasedAt != h.Timestamp || rel.DataHash != r.EntityDataHash || rel.RequestID != c.RequestID || rel.TxID != tx || rel.DeclarationRef.ID != r.EntityID || rel.DeclarationRef.Version != r.Version || rel.DeclarationRef.DataHash != h.OldDataHash || rel.Authority.IdentityID != actor || rel.Authority.Scope != "CUSTOMS_RELEASE" || rel.Authority.GrantRevision < 1 {
			return 0, ErrUnconfirmed
		}
		return h.Timestamp, nil
	}
	if r.ReleaseID != "" || !validID(r.ApplicationID) || r.ApplicationID != p.ApplicationID || r.ApplicationRevision < 1 || r.ApplicationRevision-1 != p.ExpectedRevision || r.ApplicationStatus != customsExpected(c.Method) || !txPattern.MatchString(r.ApplicationDataHash) || r.Version < 0 || r.Revision != r.Version || r.Version == 0 && (r.Status != "" || r.DocumentID != "" || r.EntityDataHash != "") || r.Version > 0 && (r.Status != "APPROVED" || !validID(r.DocumentID) || !txPattern.MatchString(r.EntityDataHash)) {
		return 0, ErrUnconfirmed
	}
	if c.Method == "CreateCustomsApplication" && (r.EntityID != p.DeclarationID || r.ContractVersion != p.ContractVersion || r.Version != p.BaseVersion) {
		return 0, ErrUnconfirmed
	}
	n := int64(0)
	if c.Method == "ApproveCustomsApplication" {
		n = r.Version
		if n != p.ExpectedCustomsRevision+1 || r.DocumentID != p.DocumentID || n < 1 {
			return 0, ErrUnconfirmed
		}
	}
	h, e := check(CustomsQuery{OrderID: r.OrderID, ApplicationID: r.ApplicationID, StartRevision: r.ApplicationRevision, Limit: 1}, "CUSTOMS_APPLICATION", r.ApplicationID, r.ApplicationStatus, r.ApplicationDataHash, r.EntityID, r.ApplicationRevision, n)
	if e != nil || h.OldVersion != 0 {
		return 0, ErrUnconfirmed
	}
	oldOK := false
	switch c.Method {
	case "CreateCustomsApplication":
		oldOK = h.OldStatus == "" && h.OldDataHash == ""
	case "UpdateCustomsApplicationDraft", "SubmitCustomsApplication":
		oldOK = h.OldStatus == "DRAFT"
	case "WithdrawCustomsApplication":
		oldOK = h.OldStatus == "DRAFT" || h.OldStatus == "PENDING_REVIEW"
	case "ApproveCustomsApplication", "RejectCustomsApplication":
		oldOK = h.OldStatus == "PENDING_REVIEW"
	}
	if !oldOK || h.Revision > 1 && !txPattern.MatchString(h.OldDataHash) {
		return 0, ErrUnconfirmed
	}
	if role == "CUSTOMS" {
		aq := CustomsQuery{OrderID: r.OrderID, ApplicationID: r.ApplicationID}
		v, e := query("GetCustomsApplication", aq)
		a, pe := ParseCustomsFile(v, aq)
		if e != nil || pe != nil || a.DeclarationID != r.EntityID || a.CustomsID != actor || a.ReviewerID != actor || a.Status != r.ApplicationStatus || a.Revision != r.ApplicationRevision || a.ApprovedVersion != n || a.ContractVersion != r.ContractVersion || a.Authority.IdentityID != actor || a.Authority.Scope != "CUSTOMS_REVIEW" || a.Authority.GrantRevision < 1 {
			return 0, ErrUnconfirmed
		}
		if c.Method == "ApproveCustomsApplication" {
			fq := CustomsQuery{OrderID: r.OrderID, DeclarationID: r.EntityID, Version: n}
			v, e = query("GetCustomsVersion", fq)
			f, pe := ParseCustomsFile(v, fq)
			if e != nil || pe != nil || f.ApplicationID != r.ApplicationID || f.ReviewerID != actor || f.TxID != tx || f.DataHash != r.EntityDataHash || f.ContractVersion != r.ContractVersion || f.DocumentID != r.DocumentID || f.DocumentVersion != n || f.CreatedAt != h.Timestamp || f.DocumentFile != a.DocumentFile || f.Authority.IdentityID != actor || f.Authority.Scope != "CUSTOMS_REVIEW" || f.Authority.GrantRevision < 1 {
				return 0, ErrUnconfirmed
			}
			oh, e := check(CustomsQuery{OrderID: r.OrderID, DeclarationID: r.EntityID, StartRevision: r.Revision, Limit: 1}, "CUSTOMS", r.EntityID, r.Status, r.EntityDataHash, r.ApplicationID, r.Revision, n)
			if e != nil || oh.Timestamp != h.Timestamp || oh.OldVersion != n-1 || n == 1 && oh.OldStatus != "" || n > 1 && oh.OldStatus != "APPROVED" {
				return 0, ErrUnconfirmed
			}
		}
	}
	if c.Method == "CreateCustomsApplication" || c.Method == "UpdateCustomsApplicationDraft" {
		if !validCustomsFile(p.DocumentFile) {
			return 0, ErrUnconfirmed
		}
	}
	return h.Timestamp, nil
}

// verifyCustoms：审计并校验业务数据及状态管理
func (g *Transactions) verifyCustoms(ctx context.Context, role, tx string, c Command) (Evidence, error) {
	var out Evidence
	var receipt Response
	var actor Caller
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
		actor = a
		receipt = rec
		if role == "customs" {
			return nil, nil
		}
		q := func(m string, v any) (json.RawMessage, error) {
			p, _ := json.Marshal(v)
			return run(t, m, map[string][]byte{"data": p})
		}
		if _, e := checkCustoms(c, tx, a.Identity.ID, strings.ToUpper(role), rec.Result, q); e != nil {
			return nil, e
		}
		out = Evidence{TxID: tx, Outcome: "SUCCESS", Result: bytes.Clone(rec.Result)}
		return nil, nil
	})
	if e != nil || role != "customs" || out.Outcome != "" {
		return out, e
	}
	_, e = g.manager.use(ctx, "exporter", func(t Transport, a Caller) (json.RawMessage, error) {
		q := func(m string, v any) (json.RawMessage, error) {
			p, _ := json.Marshal(v)
			return run(t, m, map[string][]byte{"data": p})
		}
		v, e := q("GetTradeOrder", map[string]string{"order_id": c.BusinessID})
		var o struct {
			OrderID    string `json:"order_id"`
			ExporterID string `json:"exporter_id"`
		}
		if e != nil || json.Unmarshal(v, &o) != nil || o.OrderID != c.BusinessID || o.ExporterID != a.Identity.ID {
			return nil, ErrUnconfirmed
		}
		if _, e = checkCustoms(c, tx, actor.Identity.ID, "CUSTOMS", receipt.Result, q); e != nil {
			return nil, e
		}
		out = Evidence{TxID: tx, Outcome: "SUCCESS", Result: bytes.Clone(receipt.Result)}
		return nil, nil
	})
	return out, e
}
