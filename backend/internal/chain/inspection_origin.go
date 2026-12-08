package chain

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
)

var inspectionOriginMethods = map[string]string{"RequestInspection": "importer", "WithdrawInspection": "importer", "ApproveInspection": "inspector", "RejectInspection": "inspector", "CreateOriginApplication": "exporter", "UpdateOriginApplicationDraft": "exporter", "SubmitOriginApplication": "exporter", "WithdrawOriginApplication": "exporter", "ApproveOriginApplication": "inspector", "RejectOriginApplication": "inspector"}

func IsInspectionOriginMethod(m string) bool { _, ok := inspectionOriginMethods[m]; return ok }
func AllowedInspectionOriginMethod(role, m string) bool {
	return IsInspectionOriginMethod(m) && inspectionOriginMethods[m] == role
}
func IsInspectionMethod(m string) bool {
	return IsInspectionOriginMethod(m) && strings.HasSuffix(m, "Inspection")
}
func InspectionOriginReader(role, m string) bool {
	party := BLReader(role)
	reg := role == "inspector" || role == "customs"
	switch m {
	case "ListInspections", "GetInspectionHistory", "ListOriginApplications", "ListOriginVersions", "GetOriginHistory":
		return party
	case "GetInspection", "GetInspectionReport", "VerifyInspectionReportHash", "GetOriginCertificate", "GetOriginByOrder", "GetOriginVersion", "VerifyOriginHash":
		return party || reg
	case "GetOriginApplication":
		return party || role == "inspector"
	}
	return false
}

type InspectionOriginQuery struct {
	OrderID         string `json:"order_id"`
	InspectionID    string `json:"inspection_id,omitempty"`
	ReportID        string `json:"report_id,omitempty"`
	ApplicationID   string `json:"application_id,omitempty"`
	OriginID        string `json:"origin_id,omitempty"`
	ContractVersion int64  `json:"contract_version,omitempty"`
	Version         int64  `json:"version,omitempty"`
	StartVersion    int64  `json:"start_version,omitempty"`
	StartRevision   int64  `json:"start_revision,omitempty"`
	Limit           int64  `json:"limit,omitempty"`
	Cursor          string `json:"cursor,omitempty"`
	FileHash        string `json:"file_hash,omitempty"`
	DataHash        string `json:"data_hash,omitempty"`
}

func (m *Manager) InspectionOriginRead(ctx context.Context, role, method string, q InspectionOriginQuery) (json.RawMessage, error) {
	if !InspectionOriginReader(role, method) || !validID(q.OrderID) || q.Version < 0 || q.ContractVersion < 0 || q.StartVersion < 0 || q.StartRevision < 0 || q.Limit < 0 || q.Limit > 100 {
		return nil, ErrProtocol
	}
	for _, id := range []string{q.InspectionID, q.ReportID, q.ApplicationID, q.OriginID, q.Cursor} {
		if id != "" && !validID(id) {
			return nil, ErrProtocol
		}
	}
	if q.FileHash != "" && !txPattern.MatchString(q.FileHash) || q.DataHash != "" && !txPattern.MatchString(q.DataHash) || q.FileHash != "" && q.DataHash != "" {
		return nil, ErrProtocol
	}
	return m.orderRead(ctx, role, method, q)
}

type InspectionOriginResult struct {
	OrderID             string `json:"order_id"`
	ContractVersion     int64  `json:"contract_version"`
	EntityType          string `json:"entity_type"`
	EntityID            string `json:"entity_id"`
	Status              string `json:"status"`
	Version             int64  `json:"version"`
	Revision            int64  `json:"revision"`
	ApplicationID       string `json:"application_id"`
	ApplicationStatus   string `json:"application_status"`
	ApplicationRevision int64  `json:"application_revision"`
	ApplicationDataHash string `json:"application_data_hash"`
	EntityDataHash      string `json:"entity_data_hash"`
	ReportDataHash      string `json:"report_data_hash"`
	ReportID            string `json:"report_id"`
	DocumentID          string `json:"document_id"`
	BLID                string `json:"bl_id"`
	ShipmentID          string `json:"shipment_id"`
	RequestID           string `json:"request_id"`
	TxID                string `json:"tx_id"`
}
type ioRequest struct {
	InspectionID           string `json:"inspection_id"`
	ReportID               string `json:"report_id"`
	ApplicationID          string `json:"application_id"`
	OriginID               string `json:"origin_id"`
	InspectorID            string `json:"inspector_id"`
	ShipmentID             string `json:"shipment_id"`
	DocumentID             string `json:"document_id"`
	ContractVersion        int64  `json:"contract_version"`
	ExpectedRevision       int64  `json:"expected_revision"`
	ExpectedOriginRevision int64  `json:"expected_origin_revision"`
	BaseVersion            int64  `json:"base_version"`
	Reason                 string `json:"reason"`
	Findings               string `json:"findings"`
	InspectionPlace        string `json:"inspection_place"`
	InspectedQuantity      int64  `json:"inspected_quantity"`
	InspectionTime         int64  `json:"inspection_time"`
	DocumentFile
}
type tradeEntityEvent struct {
	EntityType      string `json:"entity_type"`
	EntityID        string `json:"entity_id"`
	OrderID         string `json:"order_id"`
	Action          string `json:"action"`
	OldStatus       string `json:"old_status"`
	NewStatus       string `json:"new_status"`
	OldDataHash     string `json:"old_data_hash"`
	NewDataHash     string `json:"new_data_hash"`
	RelatedID       string `json:"related_id"`
	OperatorID      string `json:"operator_id"`
	OperatorRole    string `json:"operator_role"`
	Reason          string `json:"reason"`
	RequestID       string `json:"request_id"`
	TxID            string `json:"tx_id"`
	ContractVersion int64  `json:"contract_version"`
	Revision        int64  `json:"revision"`
	OldVersion      int64  `json:"old_version"`
	NewVersion      int64  `json:"new_version"`
	Timestamp       int64  `json:"timestamp"`
}
type IOFile struct {
	OrderID           string `json:"order_id"`
	InspectionID      string `json:"inspection_id"`
	ReportID          string `json:"report_id"`
	OriginID          string `json:"origin_id"`
	ApplicationID     string `json:"application_id"`
	InspectorID       string `json:"inspector_id"`
	IssuerID          string `json:"issuer_id"`
	ShipmentID        string `json:"shipment_id"`
	DocumentID        string `json:"document_id"`
	ContractVersion   int64  `json:"contract_version"`
	Version           int64  `json:"version"`
	DocumentVersion   int64  `json:"document_version"`
	Result            string `json:"result"`
	DataHash          string `json:"data_hash"`
	TxID              string `json:"tx_id"`
	CreatedAt         int64  `json:"created_at"`
	IssuedAt          int64  `json:"issued_at"`
	InspectionTime    int64  `json:"inspection_time"`
	InspectedQuantity int64  `json:"inspected_quantity"`
	InspectionPlace   string `json:"inspection_place"`
	Findings          string `json:"findings"`
	DocumentFile
	File      *DocumentFile `json:"file"`
	Authority struct {
		IdentityID    string `json:"identity_id"`
		Scope         string `json:"scope"`
		GrantRevision int64  `json:"grant_revision"`
	} `json:"authority"`
}

// ParseIOFile：解析贸易视图及监管单证数据。
func ParseIOFile(raw []byte, q InspectionOriginQuery) (IOFile, error) {
	var f IOFile
	if q.OriginID != "" {
		var v struct {
			Version json.RawMessage `json:"version"`
		}
		if json.Unmarshal(raw, &v) != nil {
			return f, ErrProtocol
		}
		if len(v.Version) > 0 && v.Version[0] == '{' {
			raw = v.Version
		}
	}
	if json.Unmarshal(raw, &f) != nil || f.OrderID != q.OrderID || f.ContractVersion < 1 || !txPattern.MatchString(f.DataHash) {
		return f, ErrProtocol
	}
	prefix := "inspection_reports"
	if q.OriginID != "" {
		prefix = "certificates_of_origin"
		if f.OriginID != q.OriginID || f.Version != q.Version {
			return f, ErrProtocol
		}
	} else if f.ReportID != q.ReportID || q.InspectionID != "" && f.InspectionID != q.InspectionID {
		return f, ErrProtocol
	}
	if f.File != nil {
		if f.DocumentFile != (DocumentFile{}) && f.DocumentFile != *f.File {
			return f, ErrProtocol
		}
		f.DocumentFile = *f.File
	}
	if !txPattern.MatchString(f.Hash) || f.URI != prefix+"/"+f.Hash+".pdf" || f.Name == "" {
		return f, ErrProtocol
	}
	return f, nil
}
func ioExpected(m string) string {
	switch m {
	case "RequestInspection":
		return "PENDING"
	case "WithdrawInspection":
		return "WITHDRAWN"
	case "ApproveInspection":
		return "PASSED"
	case "RejectInspection":
		return "FAILED"
	case "CreateOriginApplication", "UpdateOriginApplicationDraft":
		return "DRAFT"
	case "SubmitOriginApplication":
		return "PENDING_REVIEW"
	case "WithdrawOriginApplication":
		return "WITHDRAWN"
	case "RejectOriginApplication":
		return "REJECTED"
	case "ApproveOriginApplication":
		return "APPROVED"
	}
	return ""
}
func checkIO(c Command, tx, actor, role string, raw []byte, query func(string, any) (json.RawMessage, error)) error {
	var r InspectionOriginResult
	var p ioRequest
	if !txPattern.MatchString(tx) || !validID(actor) || !c.Valid(strings.ToLower(role)) || json.Unmarshal(raw, &r) != nil || json.Unmarshal(c.Payload, &p) != nil || r.OrderID != c.BusinessID || r.RequestID != c.RequestID || r.TxID != tx || r.ContractVersion < 1 || !validID(r.EntityID) || !validID(r.ApplicationID) || r.ApplicationRevision < 1 || p.ExpectedRevision != r.ApplicationRevision-1 || r.ApplicationStatus != ioExpected(c.Method) || !txPattern.MatchString(r.ApplicationDataHash) {
		return ErrUnconfirmed
	}
	ins := IsInspectionMethod(c.Method)
	kind := "ORIGIN_APPLICATION"
	id := p.ApplicationID
	history := "GetOriginHistory"
	q := InspectionOriginQuery{OrderID: r.OrderID, ApplicationID: id, StartRevision: r.ApplicationRevision, Limit: 1}
	related := r.EntityID
	reason := p.Reason
	newVersion := int64(0)
	if ins {
		kind = "INSPECTION"
		id = p.InspectionID
		history = "GetInspectionHistory"
		q.ApplicationID = ""
		q.InspectionID = id
		related = r.ReportID
		if r.EntityType != "INSPECTION" || r.EntityID != id || r.Status != r.ApplicationStatus || r.Revision != r.ApplicationRevision || r.Version != 0 || !validID(r.ShipmentID) || !validID(r.BLID) {
			return ErrUnconfirmed
		}
		if c.Method == "RequestInspection" && p.ShipmentID != r.ShipmentID {
			return ErrUnconfirmed
		}
		if r.EntityDataHash != "" || r.DocumentID != "" {
			return ErrUnconfirmed
		}
		if role == "INSPECTOR" {
			if r.Revision != 2 || r.ReportID != p.ReportID || !validID(r.ReportID) || !txPattern.MatchString(r.ReportDataHash) {
				return ErrUnconfirmed
			}
			reason = p.Findings
		} else if r.ReportID != "" || r.ReportDataHash != "" || c.Method == "RequestInspection" && r.Revision != 1 || c.Method == "WithdrawInspection" && r.Revision != 2 {
			return ErrUnconfirmed
		}
	} else {
		if r.EntityType != "ORIGIN" || r.Version < 0 || r.Revision != r.Version || r.ReportID != "" || r.ReportDataHash != "" || r.BLID != "" || r.ShipmentID != "" || (r.Version == 0 && (r.Status != "" || r.DocumentID != "" || r.EntityDataHash != "")) || (r.Version > 0 && (r.Status != "ISSUED" || !validID(r.DocumentID) || !txPattern.MatchString(r.EntityDataHash))) || c.Method == "CreateOriginApplication" && (r.EntityID != p.OriginID || r.ContractVersion != p.ContractVersion || r.Version != p.BaseVersion) {
			return ErrUnconfirmed
		}
		if c.Method == "ApproveOriginApplication" {
			newVersion = r.Version
			if r.Version != p.ExpectedOriginRevision+1 || r.Revision != r.Version || r.Status != "ISSUED" || r.DocumentID != p.DocumentID {
				return ErrUnconfirmed
			}
		}
	}
	if r.ApplicationID != id {
		return ErrUnconfirmed
	}
	check := func(method string, q InspectionOriginQuery, kind, id, status, hash, related string, rev, version int64) (tradeEntityEvent, error) {
		var page struct {
			Items []tradeEntityEvent `json:"items"`
		}
		v, e := query(method, q)
		if e != nil || json.Unmarshal(v, &page) != nil || len(page.Items) != 1 {
			return tradeEntityEvent{}, ErrUnconfirmed
		}
		h := page.Items[0]
		if h.EntityType != kind || h.EntityID != id || h.OrderID != r.OrderID || h.ContractVersion != r.ContractVersion || h.Action != c.Method || h.OperatorID != actor || h.OperatorRole != role || h.RequestID != c.RequestID || h.TxID != tx || h.Revision != rev || h.NewStatus != status || h.NewDataHash != hash || h.RelatedID != related || h.NewVersion != version || h.Reason != reason || h.Timestamp <= 0 {
			return h, ErrUnconfirmed
		}
		return h, nil
	}
	h, e := check(history, q, kind, id, r.ApplicationStatus, r.ApplicationDataHash, related, r.ApplicationRevision, newVersion)
	if e != nil {
		return e
	}
	oldOK := false
	switch c.Method {
	case "RequestInspection", "CreateOriginApplication":
		oldOK = h.OldStatus == "" && h.OldDataHash == ""
	case "WithdrawInspection", "ApproveInspection", "RejectInspection":
		oldOK = h.OldStatus == "PENDING"
	case "UpdateOriginApplicationDraft", "SubmitOriginApplication":
		oldOK = h.OldStatus == "DRAFT"
	case "WithdrawOriginApplication":
		oldOK = h.OldStatus == "DRAFT" || h.OldStatus == "PENDING_REVIEW"
	case "ApproveOriginApplication", "RejectOriginApplication":
		oldOK = h.OldStatus == "PENDING_REVIEW"
	}
	if !oldOK || h.OldVersion != 0 || h.Revision > 1 && !txPattern.MatchString(h.OldDataHash) {
		return ErrUnconfirmed
	}
	if role == "INSPECTOR" {
		if ins {
			v, e := query("GetInspection", InspectionOriginQuery{OrderID: r.OrderID, InspectionID: id})
			var a struct {
				Application struct {
					ID          string `json:"inspection_id"`
					OrderID     string `json:"order_id"`
					InspectorID string `json:"inspector_id"`
					ReportID    string `json:"report_id"`
					Status      string `json:"status"`
				} `json:"application"`
			}
			if e != nil || json.Unmarshal(v, &a) != nil || a.Application.ID != id || a.Application.OrderID != r.OrderID || a.Application.InspectorID != actor || a.Application.ReportID != p.ReportID || a.Application.Status != r.Status || r.ReportID != p.ReportID {
				return ErrUnconfirmed
			}
			fq := InspectionOriginQuery{OrderID: r.OrderID, InspectionID: id, ReportID: r.ReportID}
			v, e = query("GetInspectionReport", fq)
			if e != nil {
				return ErrUnconfirmed
			}
			f, e := ParseIOFile(v, fq)
			if e != nil || f.TxID != tx || f.InspectorID != actor || f.ShipmentID != r.ShipmentID || f.ContractVersion != r.ContractVersion || f.Authority.IdentityID != actor || f.Authority.Scope != "CARGO_INSPECTION" || f.Authority.GrantRevision < 1 || f.Result != r.Status || f.CreatedAt != h.Timestamp || f.DataHash != r.ReportDataHash || f.DocumentFile != p.DocumentFile || f.InspectionTime != p.InspectionTime || f.InspectedQuantity != p.InspectedQuantity || f.InspectionPlace != p.InspectionPlace || f.Findings != p.Findings {
				return ErrUnconfirmed
			}
		} else {
			v, e := query("GetOriginApplication", InspectionOriginQuery{OrderID: r.OrderID, ApplicationID: id})
			var a struct {
				ID            string `json:"application_id"`
				OrderID       string `json:"order_id"`
				OriginID      string `json:"origin_id"`
				InspectorID   string `json:"inspector_id"`
				ReviewerID    string `json:"reviewer_id"`
				Status        string `json:"status"`
				IssuedVersion int64  `json:"issued_version"`
			}
			if e != nil || json.Unmarshal(v, &a) != nil || a.ID != id || a.OrderID != r.OrderID || a.OriginID != r.EntityID || a.InspectorID != actor || a.ReviewerID != actor || a.Status != r.ApplicationStatus || a.IssuedVersion != newVersion {
				return ErrUnconfirmed
			}
			if c.Method == "ApproveOriginApplication" {
				fq := InspectionOriginQuery{OrderID: r.OrderID, OriginID: r.EntityID, Version: r.Version}
				v, e = query("GetOriginVersion", fq)
				if e != nil {
					return ErrUnconfirmed
				}
				f, e := ParseIOFile(v, fq)
				if e != nil || f.TxID != tx || f.ApplicationID != id || f.IssuerID != actor || f.ContractVersion != r.ContractVersion || f.DocumentID != p.DocumentID || f.DocumentVersion != r.Version || f.Authority.IdentityID != actor || f.Authority.Scope != "ORIGIN_CERTIFICATION" || f.Authority.GrantRevision < 1 || f.CreatedAt != h.Timestamp || f.DataHash != r.EntityDataHash || f.DocumentFile != p.DocumentFile {
					return ErrUnconfirmed
				}
				fq.StartRevision = r.Revision
				fq.Limit = 1
				fq.Version = 0
				oh, e := check("GetOriginHistory", fq, "ORIGIN", r.EntityID, r.Status, r.EntityDataHash, id, r.Revision, r.Version)
				if e != nil || oh.Timestamp != h.Timestamp || oh.OldVersion != r.Version-1 {
					return ErrUnconfirmed
				}
			}
		}
	}
	return nil
}
func (g *Transactions) verifyInspectionOrigin(ctx context.Context, role, tx string, c Command) (Evidence, error) {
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
		if role == "inspector" {
			return nil, nil
		}
		q := func(m string, v any) (json.RawMessage, error) {
			p, _ := json.Marshal(v)
			return run(t, m, map[string][]byte{"data": p})
		}
		if e := checkIO(c, tx, a.Identity.ID, strings.ToUpper(role), rec.Result, q); e != nil {
			return nil, e
		}
		out = Evidence{TxID: tx, Outcome: "SUCCESS", Result: bytes.Clone(rec.Result)}
		return nil, nil
	})
	if e != nil || role != "inspector" || out.Outcome != "" {
		return out, e
	}
	_, e = g.manager.use(ctx, "exporter", func(t Transport, a Caller) (json.RawMessage, error) {
		q := func(m string, v any) (json.RawMessage, error) {
			p, _ := json.Marshal(v)
			return run(t, m, map[string][]byte{"data": p})
		}
		raw, e := q("GetTradeOrder", map[string]string{"order_id": c.BusinessID})
		var o struct {
			OrderID    string `json:"order_id"`
			ExporterID string `json:"exporter_id"`
		}
		if e != nil || json.Unmarshal(raw, &o) != nil || o.OrderID != c.BusinessID || o.ExporterID != a.Identity.ID {
			return nil, ErrUnconfirmed
		}
		if e = checkIO(c, tx, actor.Identity.ID, "INSPECTOR", receipt.Result, q); e != nil {
			return nil, e
		}
		out = Evidence{TxID: tx, Outcome: "SUCCESS", Result: bytes.Clone(receipt.Result)}
		return nil, nil
	})
	return out, e
}
