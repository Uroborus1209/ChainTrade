package chain

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
)

var blMethods = map[string]string{"CreateBLDraft": "carrier", "UpdateBLDraft": "carrier", "WithdrawBLDraft": "carrier", "IssueBL": "carrier", "AcceptBL": "exporter", "ObjectBL": "exporter", "ProposeBLAmendment": "carrier", "ApproveBLAmendment": "exporter", "RejectBLAmendment": "exporter"}

func IsBLMethod(m string) bool { _, ok := blMethods[m]; return ok || IsBLFlowMethod(m) }
func AllowedBLMethod(role, m string) bool {
	r, ok := blMethods[m]
	return ok && r == role || AllowedBLFlowMethod(role, m)
}
func BLReader(role string) bool {
	return role == "exporter" || role == "importer" || role == "carrier" || role == "bank"
}

type BLQuery struct {
	OrderID       string `json:"order_id"`
	BLID          string `json:"bl_id,omitempty"`
	AmendmentID   string `json:"amendment_id,omitempty"`
	TransferID    string `json:"transfer_id,omitempty"`
	SurrenderID   string `json:"surrender_id,omitempty"`
	Version       int64  `json:"version,omitempty"`
	StartVersion  int64  `json:"start_version,omitempty"`
	StartRevision int64  `json:"start_revision,omitempty"`
	Limit         int64  `json:"limit,omitempty"`
	Cursor        string `json:"cursor,omitempty"`
	FileHash      string `json:"file_hash,omitempty"`
	DataHash      string `json:"data_hash,omitempty"`
}

func (m *Manager) BLRead(ctx context.Context, role, method string, q BLQuery) (json.RawMessage, error) {
	if !BLReader(role) || !validID(q.OrderID) {
		return nil, ErrProtocol
	}
	switch method {
	case "GetBL", "GetBLByOrder", "ListBLDrafts", "GetBLVersion", "ListBLVersions", "GetBLAmendment", "ListBLAmendments", "GetBLHistory", "VerifyBLFileHash", "VerifyBLVersionHash", "GetBLTransfer", "ListBLTransfers", "GetBLSurrender", "ListBLSurrenders":
	default:
		return nil, ErrProtocol
	}
	for _, v := range []string{q.BLID, q.AmendmentID, q.TransferID, q.SurrenderID, q.Cursor} {
		if v != "" && !validID(v) {
			return nil, ErrProtocol
		}
	}
	if q.Version < 0 || q.StartVersion < 0 || q.StartRevision < 0 || q.Limit < 0 || q.Limit > 100 {
		return nil, ErrProtocol
	}
	return m.orderRead(ctx, role, method, q)
}

type BLTransport struct {
	VesselName       string   `json:"vessel_name"`
	VoyageNo         string   `json:"voyage_no"`
	PortOfLoading    string   `json:"port_of_loading"`
	PortOfDischarge  string   `json:"port_of_discharge"`
	PlaceOfIssue     string   `json:"place_of_issue"`
	PackageType      string   `json:"package_type"`
	ShippingMarks    string   `json:"shipping_marks"`
	FreightTerm      string   `json:"freight_term"`
	Remarks          string   `json:"remarks"`
	OnBoardDate      int64    `json:"on_board_date"`
	PackageCount     int64    `json:"package_count"`
	GrossWeightGram  int64    `json:"gross_weight_gram"`
	MeasurementCM3   int64    `json:"measurement_cm3"`
	ContainerNumbers []string `json:"container_numbers"`
	SealNumbers      []string `json:"seal_numbers"`
}
type BLGoods struct {
	GoodsName    string `json:"goods_name"`
	GoodsDesc    string `json:"goods_desc"`
	QuantityUnit string `json:"quantity_unit"`
	Quantity     int64  `json:"quantity"`
}
type BLDraftData struct {
	BLID            string `json:"bl_id"`
	OrderID         string `json:"order_id"`
	ContractVersion int64  `json:"contract_version"`
	BLGoods
	BLTransport
	DocumentFile
}
type BLMaster struct {
	BLID               string `json:"bl_id"`
	OrderID            string `json:"order_id"`
	ContractVersion    int64  `json:"contract_version"`
	Status             string `json:"status"`
	ConfirmationStatus string `json:"confirmation_status"`
	HolderID           string `json:"holder_id"`
	Version            int64  `json:"version"`
	Revision           int64  `json:"revision"`
	LCID               string `json:"lc_id"`
	LCVersion          int64  `json:"lc_version"`
	DocumentID         string `json:"document_id"`
	TransferCount      int64  `json:"transfer_count"`
}
type BLResult struct {
	BLMaster
	TransferID        string `json:"transfer_id"`
	TransferStatus    string `json:"transfer_status"`
	TransferRevision  int64  `json:"transfer_revision"`
	SurrenderID       string `json:"surrender_id"`
	SurrenderStatus   string `json:"surrender_status"`
	SurrenderRevision int64  `json:"surrender_revision"`
	AmendmentID       string `json:"amendment_id"`
	AmendmentStatus   string `json:"amendment_status"`
	AmendmentRevision int64  `json:"amendment_revision"`
	RequestID         string `json:"request_id"`
	TxID              string `json:"tx_id"`
	OrderRevision     int64  `json:"order_revision"`
}
type BLEvent struct {
	TransferID           string `json:"transfer_id"`
	SurrenderID          string `json:"surrender_id"`
	OldVersion           int64  `json:"old_version"`
	OldHolder            string `json:"old_holder_id"`
	OldStatus            string `json:"old_status"`
	OldConfirmation      string `json:"old_confirmation_status"`
	OldDataHash          string `json:"old_data_hash"`
	OldApplicationStatus string `json:"old_application_status"`
	Reason               string `json:"reason"`
	BLID                 string `json:"bl_id"`
	OrderID              string `json:"order_id"`
	Revision             int64  `json:"revision"`
	NewVersion           int64  `json:"new_version"`
	Action               string `json:"action"`
	Operator             string `json:"operator_id"`
	Role                 string `json:"operator_role"`
	RequestID            string `json:"request_id"`
	TxID                 string `json:"tx_id"`
	Status               string `json:"new_status"`
	Confirmation         string `json:"new_confirmation_status"`
	Holder               string `json:"new_holder_id"`
	DataHash             string `json:"new_data_hash"`
	AmendmentID          string `json:"amendment_id"`
	ApplicationStatus    string `json:"new_application_status"`
	At                   int64  `json:"timestamp"`
}
type BLVersion struct {
	BLID            string `json:"bl_id"`
	OrderID         string `json:"order_id"`
	Version         int64  `json:"version"`
	ContractVersion int64  `json:"contract_version"`
	LCID            string `json:"lc_id"`
	LCVersion       int64  `json:"lc_version"`
	DocumentID      string `json:"document_id"`
	DocumentVersion int64  `json:"document_version"`
	DataHash        string `json:"data_hash"`
	TxID            string `json:"tx_id"`
	AmendmentID     string `json:"amendment_id"`
	DocumentFile
}
type BLAmendment struct {
	ID          string       `json:"amendment_id"`
	BLID        string       `json:"bl_id"`
	OrderID     string       `json:"order_id"`
	Revision    int64        `json:"revision"`
	BaseVersion int64        `json:"base_version"`
	NewVersion  int64        `json:"new_version"`
	File        DocumentFile `json:"proposed_file"`
	AppliedAt   int64        `json:"applied_at"`
	ReviewedAt  int64        `json:"reviewed_at"`
	Status      string       `json:"status"`
}

func ParseBLVersion(raw []byte, q BLQuery) (BLVersion, error) {
	var p struct {
		Version BLVersion `json:"version"`
	}
	e := json.Unmarshal(raw, &p)
	v := p.Version
	if e != nil || v.BLID != q.BLID || v.OrderID != q.OrderID || v.Version != q.Version || v.ContractVersion < 1 || v.LCVersion < 1 || v.DocumentVersion != v.Version || !validID(v.LCID) || !validID(v.DocumentID) || !txPattern.MatchString(v.DataHash) {
		return v, ErrProtocol
	}
	return v, nil
}
func ParseBLAmendment(raw []byte, q BLQuery) (BLAmendment, error) {
	var a BLAmendment
	if json.Unmarshal(raw, &a) != nil || a.ID != q.AmendmentID || a.BLID != q.BLID || a.OrderID != q.OrderID || a.Revision < 1 {
		return a, ErrProtocol
	}
	return a, nil
}
func ParseBLDraft(raw []byte, q BLQuery) (BLMaster, BLDraftData, error) {
	var p struct {
		BL    BLMaster     `json:"bl"`
		Draft *BLDraftData `json:"draft"`
	}
	if json.Unmarshal(raw, &p) != nil || p.Draft == nil || p.BL.BLID != q.BLID || p.BL.OrderID != q.OrderID || p.BL.Status != "DRAFT" || p.BL.Version != 0 || p.BL.Revision < 1 || p.Draft.BLID != q.BLID || p.Draft.OrderID != q.OrderID || p.Draft.ContractVersion != p.BL.ContractVersion {
		return BLMaster{}, BLDraftData{}, ErrProtocol
	}
	return p.BL, *p.Draft, nil
}
func blResult(c Command, tx string, raw []byte) (BLResult, error) {
	var r BLResult
	if IsBLFlowMethod(c.Method) {
		return flowResult(c, tx, raw)
	}
	var p struct {
		BL       string `json:"bl_id"`
		CV       int64  `json:"contract_version"`
		Rev      int64  `json:"expected_revision"`
		OrderRev int64  `json:"expected_order_revision"`
		Doc      string `json:"document_id"`
		Amend    string `json:"amendment_id"`
		AppRev   int64  `json:"expected_application_revision"`
	}
	if json.Unmarshal(raw, &r) != nil || json.Unmarshal(c.Payload, &p) != nil || r.OrderID != c.BusinessID || r.RequestID != c.RequestID || r.TxID != tx || r.BLID != p.BL || !validID(r.BLID) || r.ContractVersion < 1 || r.OrderRevision < 1 || r.TransferCount != 0 {
		return r, ErrUnconfirmed
	}
	if c.Method == "CreateBLDraft" {
		if r.Revision != 1 || r.ContractVersion != p.CV {
			return r, ErrUnconfirmed
		}
	} else if p.Rev < 1 || r.Revision != p.Rev+1 {
		return r, ErrUnconfirmed
	}
	if c.Method == "CreateBLDraft" || c.Method == "UpdateBLDraft" || c.Method == "WithdrawBLDraft" {
		want := "DRAFT"
		if c.Method == "WithdrawBLDraft" {
			want = "WITHDRAWN"
		}
		if r.Status != want || r.Version != 0 || r.LCID != "" || r.DocumentID != "" || r.HolderID != "" || r.ConfirmationStatus != "" {
			return r, ErrUnconfirmed
		}
	} else {
		if r.Status != "ISSUED" || r.Version < 1 || !validID(r.LCID) || r.LCVersion < 1 || !validID(r.DocumentID) || !validID(r.HolderID) {
			return r, ErrUnconfirmed
		}
	}
	if c.Method == "IssueBL" && (r.Version != 1 || r.DocumentID != p.Doc || r.OrderRevision != p.OrderRev+1 || r.ConfirmationStatus != "PENDING") {
		return r, ErrUnconfirmed
	}
	if c.Method == "AcceptBL" && r.ConfirmationStatus != "ACCEPTED" || c.Method == "ObjectBL" && r.ConfirmationStatus != "OBJECTED" {
		return r, ErrUnconfirmed
	}
	if strings.Contains(c.Method, "BLAmendment") {
		want := map[string]string{"ProposeBLAmendment": "PENDING_HOLDER_REVIEW", "ApproveBLAmendment": "APPROVED", "RejectBLAmendment": "REJECTED"}[c.Method]
		rev := p.AppRev + 1
		if c.Method == "ProposeBLAmendment" {
			rev = 1
		}
		if !validID(r.AmendmentID) || r.AmendmentID != p.Amend || r.AmendmentStatus != want || r.AmendmentRevision != rev || c.Method == "ApproveBLAmendment" && (r.Version < 2 || r.ConfirmationStatus != "ACCEPTED") {
			return r, ErrUnconfirmed
		}
	} else if r.AmendmentID != "" || r.AmendmentStatus != "" || r.AmendmentRevision != 0 {
		return r, ErrUnconfirmed
	}
	return r, nil
}
func blEvent(raw []byte, c Command, r BLResult, actor, role string) (BLEvent, error) {
	var p struct {
		Items []BLEvent `json:"items"`
	}
	if json.Unmarshal(raw, &p) != nil || len(p.Items) != 1 {
		return BLEvent{}, ErrUnconfirmed
	}
	h := p.Items[0]
	if h.BLID != r.BLID || h.OrderID != r.OrderID || h.Revision != r.Revision || h.NewVersion != r.Version || h.Action != c.Method || h.Operator != actor || h.Role != strings.ToUpper(role) || h.RequestID != c.RequestID || h.TxID != r.TxID || h.Status != r.Status || h.Confirmation != r.ConfirmationStatus || h.Holder != r.HolderID || h.AmendmentID != r.AmendmentID || (!IsBLFlowMethod(c.Method) && h.ApplicationStatus != r.AmendmentStatus) || h.At <= 0 || !txPattern.MatchString(h.DataHash) {
		return h, ErrUnconfirmed
	}
	return h, nil
}

// blDraftHash：按合约字段顺序计算提单草稿摘要。
func blDraftHash(g BLGoods, tr BLTransport, f DocumentFile) string {
	if len(tr.ContainerNumbers) == 0 {
		tr.ContainerNumbers = nil
	}
	if len(tr.SealNumbers) == 0 {
		tr.SealNumbers = nil
	}
	b, _ := json.Marshal(struct {
		BLGoods
		BLTransport
		DocumentFile
	}{g, tr, f})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
func (g *Transactions) verifyBL(ctx context.Context, role, tx string, c Command) (Evidence, error) {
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
		r, err := blResult(c, tx, rec.Result)
		if err != nil {
			return nil, err
		}
		query := func(method string, q any) (json.RawMessage, error) {
			p, _ := json.Marshal(q)
			return run(t, method, map[string][]byte{"data": p})
		}
		q := BLQuery{OrderID: r.OrderID, BLID: r.BLID, AmendmentID: r.AmendmentID, StartRevision: r.Revision, Version: r.Version, Limit: 1}
		raw, err := query("GetBLHistory", q)
		if err != nil {
			return nil, ErrUnconfirmed
		}
		h, err := blEvent(raw, c, r, a.Identity.ID, role)
		if err != nil {
			return nil, err
		}
		if c.Method == "CreateBLDraft" || c.Method == "UpdateBLDraft" {
			var p struct {
				BLTransport
				DocumentFile
			}
			var v struct {
				OrderID string `json:"order_id"`
				Version int64  `json:"version"`
				Data    struct {
					OrderID string `json:"order_id"`
					BLGoods
				} `json:"order_data"`
			}
			raw, err = query("GetOrderVersion", map[string]any{"order_id": r.OrderID, "version": r.ContractVersion})
			if err != nil || json.Unmarshal(raw, &v) != nil || v.OrderID != r.OrderID || v.Version != r.ContractVersion || v.Data.OrderID != r.OrderID || json.Unmarshal(c.Payload, &p) != nil || blDraftHash(v.Data.BLGoods, p.BLTransport, p.DocumentFile) != h.DataHash {
				return nil, ErrUnconfirmed
			}
		}
		if r.Version > 0 {
			raw, err = query("GetBLVersion", q)
			if err != nil {
				return nil, ErrUnconfirmed
			}
			v, err := ParseBLVersion(raw, q)
			if err != nil || v.DataHash != h.DataHash || v.ContractVersion != r.ContractVersion || v.LCID != r.LCID || v.LCVersion != r.LCVersion || v.DocumentID != r.DocumentID {
				return nil, ErrUnconfirmed
			}
			if IsBLFlowMethod(c.Method) {
				if err := verifyFlowApplication(query, c, r, h, v, a.Identity.ID, role); err != nil {
					return nil, err
				}
			}
			if c.Method == "IssueBL" || c.Method == "ApproveBLAmendment" {
				if v.TxID != tx || v.AmendmentID != r.AmendmentID {
					return nil, ErrUnconfirmed
				}
			}
			if c.Method == "ProposeBLAmendment" {
				raw, err = query("GetBLAmendment", q)
				if err != nil {
					return nil, ErrUnconfirmed
				}
				am, err := ParseBLAmendment(raw, q)
				var f DocumentFile
				if err != nil || json.Unmarshal(c.Payload, &f) != nil || am.File != f || am.AppliedAt != h.At || am.BaseVersion != r.Version {
					return nil, ErrUnconfirmed
				}
			}
			if c.Method == "ApproveBLAmendment" {
				raw, err = query("GetBLAmendment", q)
				if err != nil {
					return nil, ErrUnconfirmed
				}
				am, err := ParseBLAmendment(raw, q)
				if err != nil || am.File != v.DocumentFile || am.NewVersion != v.Version || am.ReviewedAt != h.At || am.Status != "APPROVED" {
					return nil, ErrUnconfirmed
				}
			}
			if c.Method == "IssueBL" {
				raw, err = query("ListOrderHistory", map[string]any{"order_id": r.OrderID, "start_sequence": 0, "limit": 100})
				if err != nil {
					return nil, ErrUnconfirmed
				}
				var page struct {
					Items []struct {
						OrderID   string `json:"order_id"`
						Operation string `json:"operation"`
						Operator  string `json:"operator_id"`
						Org       string `json:"operator_org"`
						TxID      string `json:"tx_id"`
						RequestID string `json:"request_id"`
						RelatedID string `json:"related_id"`
						Revision  int64  `json:"new_revision"`
						Version   int64  `json:"new_version"`
					} `json:"items"`
					More bool  `json:"has_more"`
					Next int64 `json:"next_sequence"`
				}
				found := false
				start := int64(0)
				for i := 0; i < 100; i++ {
					if json.Unmarshal(raw, &page) != nil {
						return nil, ErrUnconfirmed
					}
					for _, z := range page.Items {
						if z.TxID == tx {
							found = z.OrderID == r.OrderID && z.Operation == "ISSUE_BL" && z.Operator == a.Identity.ID && z.Org == a.Org && z.RequestID == c.RequestID && z.RelatedID == r.BLID && z.Revision == r.OrderRevision && z.Version == r.ContractVersion
							break
						}
					}
					if found || !page.More || page.Next <= start {
						break
					}
					start = page.Next
					raw, err = query("ListOrderHistory", map[string]any{"order_id": r.OrderID, "start_sequence": start, "limit": 100})
					if err != nil {
						return nil, ErrUnconfirmed
					}
				}
				if !found {
					return nil, ErrUnconfirmed
				}
			}
		}
		out = Evidence{TxID: tx, Outcome: "SUCCESS", Result: bytes.Clone(rec.Result)}
		return nil, nil
	})
	return out, e
}
