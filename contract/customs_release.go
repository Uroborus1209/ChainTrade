package main

import (
	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
	"encoding/json"
	"errors"
)

const (
	CustomsReleased                   = "RELEASED"
	KeyCustomsRelease                 = "customs_release"
	KeyCustomsReleaseUnique           = "customs_release_unique"
	ErrCustomsReleaseRequired         = "ERR_CUSTOMS_RELEASE_REQUIRED"
	ErrCustomsAlreadyReleased         = "ERR_CUSTOMS_ALREADY_RELEASED"
	ErrCustomsBLVersionMismatch       = "ERR_CUSTOMS_BL_VERSION_MISMATCH"
	ErrTradeContentLocked             = "ERR_TRADE_CONTENT_LOCKED"
	ErrCustomsReleaseEvidenceMismatch = "ERR_CUSTOMS_RELEASE_EVIDENCE_MISMATCH"
	ErrCustomsReleaseAlreadyExists    = "ERR_CUSTOMS_RELEASE_ALREADY_EXISTS"
)

type CustomsRelease struct {
	ReleaseID           string                 `json:"release_id"`
	OrderID             string                 `json:"order_id"`
	ContractVersion     int64                  `json:"contract_version"`
	ShipmentID          string                 `json:"shipment_id"`
	ArrivalEventID      string                 `json:"arrival_event_id"`
	ArrivalEventHash    string                 `json:"arrival_event_hash"`
	BLRef               TradeVersionRef        `json:"bl_ref"`
	InspectionID        string                 `json:"inspection_id"`
	ReportID            string                 `json:"report_id"`
	ReportDataHash      string                 `json:"report_data_hash"`
	ReportFileHash      string                 `json:"report_file_hash"`
	OriginRef           TradeVersionRef        `json:"origin_ref"`
	OriginDocument      TradeDocumentRef       `json:"origin_document"`
	DeclarationRef      TradeVersionRef        `json:"declaration_ref"`
	DeclarationDocument TradeDocumentRef       `json:"declaration_document"`
	CustomsID           string                 `json:"customs_id"`
	Authority           RegulatoryAuthorityRef `json:"authority"`
	ReleasePlace        string                 `json:"release_place"`
	ReleaseReason       string                 `json:"release_reason"`
	ReleasedAt          int64                  `json:"released_at"`
	DataHash            string                 `json:"data_hash"`
	RequestID           string                 `json:"request_id"`
	TxID                string                 `json:"tx_id"`
}
type ReleaseCustomsRequest struct {
	TradeRequestBase
	ReleaseID                string `json:"release_id"`
	DeclarationID            string `json:"declaration_id"`
	ExpectedOrderRevision    int64  `json:"expected_order_revision"`
	ExpectedShipmentRevision int64  `json:"expected_shipment_revision"`
	ExpectedBLRevision       int64  `json:"expected_bl_revision"`
	ExpectedOriginRevision   int64  `json:"expected_origin_revision"`
	ExpectedCustomsRevision  int64  `json:"expected_customs_revision"`
	ReleasePlace             string `json:"release_place"`
	Reason                   string `json:"reason"`
}

func customsReleaseHash(r CustomsRelease) (string, error) { r.DataHash = ""; return hashJSON(r) }
func validReleaseReplay(r *TradeOperationResult) bool {
	return r != nil && r.EntityType == "CUSTOMS" && validateID(r.EntityID) == nil && r.ContractVersion > 0 && r.Status == CustomsReleased && r.Version > 0 && r.Revision > r.Version && r.Revision-1 == r.Version && validateID(r.DocumentID) == nil && validateID(r.ReleaseID) == nil && validatePDFHash(r.EntityDataHash) == nil && r.ApplicationID == "" && r.ApplicationStatus == "" && r.ApplicationRevision == 0 && r.ApplicationDataHash == "" && r.EventID == "" && r.EventDataHash == "" && r.ReportID == "" && r.ReportDataHash == "" && r.BLID == "" && r.BLStatus == "" && r.BLRevision == 0 && r.ShipmentID == "" && r.ShipmentStatus == "" && r.ShipmentRevision == 0 && r.DeliveryID == ""
}

// 查询海关放行记录及主记录
func readCustomsRelease(o *TradeOrder) (*CustomsRelease, error) {
	if o == nil || o.Version < 1 {
		return nil, tradeCorrupted()
	}
	id, ok, e := tradeIndex(KeyCustomsReleaseUnique, o.OrderID)
	if e != nil {
		return nil, e
	}
	c, e := loadCustomsMaster(o, o.Version)
	if e != nil {
		if e.Error() != ErrCustomsNotFound {
			return nil, e
		}
		if ok {
			return nil, tradeCorrupted()
		}
		return nil, errors.New(ErrCustomsReleaseRequired)
	}
	mid := c.DeclarationID
	if !ok {
		if c.Status != CustomsApproved {
			return nil, tradeCorrupted()
		}
		if e = tradeNext(c.Revision); e != nil {
			return nil, e
		}
		if e = blAbsent(KeyCustomsHistory, versionField(mid, c.Revision+1), ErrStateCorrupted); e != nil {
			return nil, e
		}
		return nil, errors.New(ErrCustomsReleaseRequired)
	}
	var r CustomsRelease
	found, e := readJSONState(KeyCustomsRelease, id, &r)
	if e != nil {
		return nil, e
	}
	if !found || r.ReleaseID != id || r.OrderID != o.OrderID || r.ContractVersion != o.Version || r.DeclarationRef.ID != mid || r.DeclarationRef.Version != c.Version || c.Status != CustomsReleased || c.ReleaseID != id || c.ReleasedAt != r.ReleasedAt || c.UpdatedAt != r.ReleasedAt || c.Version < 1 || c.Revision-1 != c.Version || r.ReleasedAt < c.ApprovedAt || validateID(r.CustomsID) != nil || validateText(r.ReleasePlace, MaxTextLength, true) != nil || validateReason(r.ReleaseReason, false) != nil || validateID(r.RequestID) != nil || r.TxID == "" {
		return nil, tradeCorrupted()
	}
	hash, e := customsReleaseHash(r)
	if e != nil {
		return nil, e
	}
	if hash != r.DataHash {
		return nil, tradeCorrupted()
	}
	if e = checkTradeAuthority(o, r.Authority, r.CustomsID, ScopeCustomsRelease, r.ReleasedAt); e != nil {
		return nil, e
	}
	h, e := checkTradeHistory(KeyCustomsHistory, "CUSTOMS", mid, o.OrderID, o.Version, c.Revision, CustomsReleased, r.DataHash, r.ReleasedAt)
	if e != nil {
		return nil, e
	}
	if h.Action != "ReleaseCustoms" || h.OldStatus != CustomsApproved || h.OldVersion != c.Version || h.NewVersion != c.Version || h.OldDataHash != r.DeclarationRef.DataHash || h.RelatedID != id || h.OperatorID != r.CustomsID || h.OperatorRole != RoleCustoms || h.RequestID != r.RequestID || h.TxID != r.TxID || h.Reason != r.ReleaseReason {
		return nil, tradeCorrupted()
	}
	rec, found, e := loadRequestRecord(r.CustomsID, r.RequestID)
	if e != nil {
		return nil, e
	}
	var result TradeOperationResult
	if !found || json.Unmarshal([]byte(rec.Result), &result) != nil || result.ReleaseID != r.ReleaseID || result.DocumentID != c.DocumentID || result.Version != c.Version {
		return nil, tradeCorrupted()
	}
	prev, e := checkTradeHistoryPredecessor(KeyCustomsHistory, h)
	if e != nil {
		return nil, e
	}
	if prev == nil || prev.Action != "ApproveCustomsApplication" || prev.OperatorRole != RoleCustoms || prev.Timestamp != c.ApprovedAt || prev.NewVersion != c.Version {
		return nil, tradeCorrupted()
	}
	if e = auditTradeNextSlots(mid, c.Revision, KeyCustomsHistory); e != nil {
		return nil, e
	}
	return &r, nil
}
func ensureTradeContentUnlocked(o *TradeOrder) error {
	_, e := readCustomsRelease(o)
	if e != nil {
		if e.Error() == ErrCustomsReleaseRequired {
			return nil
		}
		return e
	}
	return errors.New(ErrTradeContentLocked)
}

type CustomsReleaseEvidence struct {
	BL             *BLContext
	Shipment       *Shipment
	Arrival        *ShipmentEvent
	Inspection     *InspectionReport
	Origin         *OriginCertificate
	OriginVersion  *OriginVersion
	Customs        *CustomsDeclaration
	CustomsVersion *CustomsVersion
}

func loadReleaseEvidence(o *TradeOrder) (*CustomsReleaseEvidence, error) {
	b, e := loadOrderBLContext(o)
	if e != nil {
		return nil, e
	}
	if b.BL.ConfirmationStatus != BLConfirmationAccepted || b.BL.PendingAmendmentID != "" {
		return nil, errors.New(ErrBLNotAccepted)
	}
	s, e := loadOrderShipmentContext(o, b.BL)
	if e != nil {
		return nil, e
	}
	if s.Status != ShipmentArrived && s.Status != ShipmentDelivered {
		return nil, errors.New(ErrInvalidShipmentStatus)
	}
	var n int64
	ok, e := readJSONState(KeyShipmentMilestone, s.ShipmentID+":ARRIVAL", &n)
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, tradeCorrupted()
	}
	a, e := loadShipmentEvent(s, b.BL, n)
	if e != nil {
		return nil, e
	}
	if a.EventType != "ARRIVAL" || a.EventTime != s.ArrivedAt {
		return nil, tradeCorrupted()
	}
	i, e := loadPassedInspection(o, b.BL, s)
	if e != nil {
		return nil, e
	}
	oc, ov, e := loadOrderOriginContext(o, o.Version)
	if e != nil {
		return nil, e
	}
	c, cv, e := loadOrderCustomsContext(o, o.Version)
	if e != nil {
		return nil, e
	}
	if cv.BLRef != tradeBLRef(b.Effective) {
		return nil, errors.New(ErrCustomsBLVersionMismatch)
	}
	if ov.OriginCountry != cv.OriginCountry {
		return nil, errors.New(ErrCustomsReleaseEvidenceMismatch)
	}
	for _, x := range []struct{ k, err string }{{KeyOriginPending, ErrPendingOriginApplication}, {KeyCustomsPending, ErrPendingCustomsApplication}, {KeyInspectionPending, ErrPendingInspection}} {
		if _, ok, e = tradeIndex(x.k, versionField(o.OrderID, o.Version)); e != nil {
			return nil, e
		}
		if ok {
			return nil, errors.New(x.err)
		}
	}
	return &CustomsReleaseEvidence{b, s, a, i, oc, ov, c, cv}, nil
}
func releaseFromEvidence(o *TradeOrder, x *CustomsReleaseEvidence) CustomsRelease {
	return CustomsRelease{OrderID: o.OrderID, ContractVersion: o.Version, ShipmentID: x.Shipment.ShipmentID, ArrivalEventID: x.Arrival.EventID, ArrivalEventHash: x.Arrival.DataHash, BLRef: tradeBLRef(x.BL.Effective), InspectionID: x.Inspection.InspectionID, ReportID: x.Inspection.ReportID, ReportDataHash: x.Inspection.DataHash, ReportFileHash: x.Inspection.FileHash, OriginRef: TradeVersionRef{x.Origin.OriginID, x.OriginVersion.Version, x.OriginVersion.DataHash}, OriginDocument: TradeDocumentRef{x.Origin.DocumentID, x.OriginVersion.Version, x.OriginVersion.FileHash}, DeclarationRef: TradeVersionRef{x.Customs.DeclarationID, x.CustomsVersion.Version, x.CustomsVersion.DataHash}, DeclarationDocument: TradeDocumentRef{x.Customs.DocumentID, x.CustomsVersion.Version, x.CustomsVersion.FileHash}}
}
func releaseEvidenceAt(x *CustomsReleaseEvidence, at int64) bool {
	return at >= x.Arrival.Timestamp && at >= x.Inspection.CreatedAt && at >= x.OriginVersion.CreatedAt && at >= x.CustomsVersion.CreatedAt && at >= x.BL.Effective.CreatedAt && at >= x.BL.BL.ConfirmedAt
}

// 加载并校验海关放行上下文
func loadCustomsReleaseContext(o *TradeOrder) (*CustomsRelease, error) {
	r, e := readCustomsRelease(o)
	if e != nil {
		return nil, e
	}
	x, e := loadReleaseEvidence(o)
	if e != nil {
		switch e.Error() {
		case ErrInspectionNotPassed, ErrBLNotAccepted, ErrInvalidShipmentStatus, ErrCustomsBLVersionMismatch, ErrCustomsReleaseEvidenceMismatch, ErrPendingOriginApplication, ErrPendingCustomsApplication, ErrPendingInspection:
			return nil, tradeCorrupted()
		}
		return nil, tradeSpecializedLinked(e)
	}
	expected := releaseFromEvidence(o, x)
	expected.ReleaseID = r.ReleaseID
	expected.CustomsID = r.CustomsID
	expected.Authority = r.Authority
	expected.ReleasePlace = r.ReleasePlace
	expected.ReleaseReason = r.ReleaseReason
	expected.ReleasedAt = r.ReleasedAt
	expected.RequestID = r.RequestID
	expected.TxID = r.TxID
	expected.DataHash = r.DataHash
	if expected != *r || !releaseEvidenceAt(x, r.ReleasedAt) {
		return nil, tradeCorrupted()
	}
	return r, nil
}
func (c *CrossBorderTradeContract) releaseCustoms() protogo.Response {
	r, e := executeReleaseCustoms()
	if e != nil {
		return sdk.Error(e.Error())
	}
	return sdk.Success(r)
}
func executeReleaseCustoms() ([]byte, error) {
	var q ReleaseCustomsRequest
	if e := decodeRequest(&q); e != nil {
		return nil, e
	}
	if validateID(q.ReleaseID) != nil || validateID(q.DeclarationID) != nil || validateText(q.ReleasePlace, MaxTextLength, true) != nil || validateReason(q.Reason, false) != nil {
		return nil, errors.New(ErrInvalidArgument)
	}
	caller, e := getCallerIdentity()
	if e != nil {
		return nil, e
	}
	o, e := loadOrder(q.OrderID)
	if e != nil {
		return nil, e
	}
	if e = requireTradeRegulatoryAccess(caller, o, ScopeCustomsRelease); e != nil {
		return nil, e
	}
	ctx, e := newIdempotencyContext(caller, q.RequestID, "ReleaseCustoms", q.OrderID, &q)
	if e != nil {
		return nil, e
	}
	data, yes, e := checkIdempotency(ctx)
	if e != nil {
		return nil, e
	}
	if yes {
		var res TradeOperationResult
		if json.Unmarshal(data, &res) != nil {
			return nil, tradeCorrupted()
		}
		r, e := loadCustomsReleaseContext(o)
		if e != nil {
			return nil, tradeSpecializedLinked(e)
		}
		if r.ReleaseID != q.ReleaseID || r.DeclarationRef.ID != q.DeclarationID || r.DataHash != res.EntityDataHash || r.CustomsID != caller.IdentityID || r.RequestID != q.RequestID || r.TxID != res.TxID || r.ReleasePlace != q.ReleasePlace || r.ReleaseReason != q.Reason {
			return nil, tradeCorrupted()
		}
		return data, nil
	}
	if e = tradeCurrent(o, o.Version); e != nil {
		return nil, e
	}
	if _, e = readCustomsRelease(o); e == nil {
		return nil, errors.New(ErrCustomsAlreadyReleased)
	} else if e.Error() != ErrCustomsReleaseRequired {
		return nil, e
	}
	x, e := loadReleaseEvidence(o)
	if e != nil {
		return nil, e
	}
	c := x.Customs
	if c.Status != CustomsApproved || c.DeclarationID != q.DeclarationID {
		return nil, errors.New(ErrInvalidCustomsStatus)
	}
	if o.Revision != q.ExpectedOrderRevision || x.Shipment.Revision != q.ExpectedShipmentRevision || x.BL.BL.Revision != q.ExpectedBLRevision || x.Origin.Revision != q.ExpectedOriginRevision || c.Revision != q.ExpectedCustomsRevision {
		return nil, errors.New(ErrRevisionConflict)
	}
	if e = tradeNext(c.Revision); e != nil {
		return nil, e
	}
	tx, e := getTransactionInfo()
	if e != nil {
		return nil, e
	}
	if !releaseEvidenceAt(x, tx.Timestamp) || tx.Timestamp < o.UpdatedAt || tx.Timestamp < x.Shipment.UpdatedAt || tx.Timestamp < x.BL.BL.UpdatedAt {
		return nil, errors.New(ErrInvalidArgument)
	}
	auth, e := tradeAuthority(caller, o, ScopeCustomsRelease, tx.Timestamp)
	if e != nil {
		return nil, e
	}
	r := releaseFromEvidence(o, x)
	r.ReleaseID = q.ReleaseID
	r.CustomsID = caller.IdentityID
	r.Authority = auth
	r.ReleasePlace = q.ReleasePlace
	r.ReleaseReason = q.Reason
	r.ReleasedAt = tx.Timestamp
	r.RequestID = q.RequestID
	r.TxID = tx.TxID
	r.DataHash, e = customsReleaseHash(r)
	if e != nil {
		return nil, e
	}
	if e = blAbsent(KeyCustomsRelease, q.ReleaseID, ErrCustomsReleaseAlreadyExists); e != nil {
		return nil, e
	}
	if e = blAbsent(KeyCustomsHistory, versionField(c.DeclarationID, c.Revision+1), ErrStateCorrupted); e != nil {
		return nil, e
	}
	c.Revision++
	c.Status = CustomsReleased
	c.ReleaseID = q.ReleaseID
	c.ReleasedAt = tx.Timestamp
	c.UpdatedAt = tx.Timestamp
	if e = createJSONState(KeyCustomsRelease, q.ReleaseID, &r); e != nil {
		return nil, e
	}
	if e = createJSONState(KeyCustomsReleaseUnique, o.OrderID, q.ReleaseID); e != nil {
		return nil, e
	}
	if e = writeJSONState(KeyCustoms, c.DeclarationID, c); e != nil {
		return nil, e
	}
	if e = tradeHistory(KeyCustomsHistory, "CUSTOMS", c.DeclarationID, o, o.Version, c.Revision, c.Version, c.Version, CustomsApproved, CustomsReleased, x.CustomsVersion.DataHash, r.DataHash, q.ReleaseID, q.Reason, caller, ctx, tx); e != nil {
		return nil, e
	}
	return saveTradeResult(TradeOperationResult{OrderID: o.OrderID, ContractVersion: o.Version, EntityType: "CUSTOMS", EntityID: c.DeclarationID, Status: c.Status, Version: c.Version, Revision: c.Revision, DocumentID: c.DocumentID, ReleaseID: q.ReleaseID, EntityDataHash: r.DataHash, RequestID: q.RequestID, TxID: tx.TxID}, ctx, tx)
}
