package main

import (
	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
	"encoding/json"
	"errors"
	"strings"
)

type TradeQueryRequest struct {
	OrderID         string `json:"order_id"`
	ContractVersion int64  `json:"contract_version"`
	ShipmentID      string `json:"shipment_id"`
	EventID         string `json:"event_id"`
	Sequence        int64  `json:"sequence"`
	InspectionID    string `json:"inspection_id"`
	ReportID        string `json:"report_id"`
	OriginID        string `json:"origin_id"`
	DeclarationID   string `json:"declaration_id"`
	ApplicationID   string `json:"application_id"`
	ReleaseID       string `json:"release_id"`
	DeliveryID      string `json:"delivery_id"`
	IdentityID      string `json:"identity_id"`
	Scope           string `json:"scope"`
	Version         int64  `json:"version"`
	StartVersion    int64  `json:"start_version"`
	StartRevision   int64  `json:"start_revision"`
	StartSequence   int64  `json:"start_sequence"`
	Cursor          string `json:"cursor"`
	Limit           int64  `json:"limit"`
	HashType        string `json:"hash_type"`
	Hash            string `json:"hash"`
	FileHash        string `json:"file_hash"`
	DataHash        string `json:"data_hash"`
}
type TradeFulfillmentStatus struct {
	IsSettled           bool     `json:"is_settled"`
	IsOrderCompleted    bool     `json:"is_order_completed"`
	OrderID             string   `json:"order_id"`
	ContractVersion     int64    `json:"contract_version"`
	OrderStatus         string   `json:"order_status"`
	ShipmentStatus      string   `json:"shipment_status"`
	InspectionStatus    string   `json:"inspection_status"`
	OriginStatus        string   `json:"origin_status"`
	CustomsStatus       string   `json:"customs_status"`
	BLStatus            string   `json:"bl_status"`
	HasValidOrigin      bool     `json:"has_valid_origin"`
	HasValidDeclaration bool     `json:"has_valid_declaration"`
	HasPassedInspection bool     `json:"has_passed_inspection"`
	IsCustomsReleased   bool     `json:"is_customs_released"`
	IsBLSurrendered     bool     `json:"is_bl_surrendered"`
	IsDelivered         bool     `json:"is_delivered"`
	IsDeliveryEligible  bool     `json:"is_delivery_eligible"`
	BlockingReasons     []string `json:"blocking_reasons"`
}

func tradeFulfillmentStatus(x *TradeFulfillmentContext) TradeFulfillmentStatus {
	r := TradeFulfillmentStatus{IsSettled: x.Settlement != nil, IsOrderCompleted: x.Completion != nil, OrderID: x.Order.OrderID, ContractVersion: x.Order.Version, OrderStatus: x.Order.Status, HasValidOrigin: x.OriginEffective != nil, HasPassedInspection: x.Inspection != nil, IsCustomsReleased: x.Release != nil, IsDelivered: x.Delivery != nil, BlockingReasons: deliveryBlockingReasons(x)}
	if x.BL != nil {
		r.BLStatus = x.BL.BL.Status
		r.IsBLSurrendered = r.BLStatus == BLStatusSurrendered || r.BLStatus == BLStatusDelivered
	}
	if x.Shipment != nil {
		r.ShipmentStatus = x.Shipment.Status
	}
	if x.Inspection != nil {
		r.InspectionStatus = x.Inspection.Result
	} else if x.InspectionPending != nil {
		r.InspectionStatus = x.InspectionPending.Status
	} else if x.Shipment != nil && x.Shipment.ArrivedAt > 0 {
		r.InspectionStatus = "NOT_PASSED"
	}
	if x.Origin != nil {
		r.OriginStatus = x.Origin.Status
	} else if x.OriginPending != nil {
		r.OriginStatus = x.OriginPending.Status
	}
	if x.Customs != nil {
		r.CustomsStatus = x.Customs.Status
		r.HasValidDeclaration = x.BL != nil && x.CustomsEffective != nil && x.CustomsEffective.BLRef == tradeBLRef(x.BL.Effective)
	} else if x.CustomsPending != nil {
		r.CustomsStatus = x.CustomsPending.Status
	}
	r.IsDeliveryEligible = len(r.BlockingReasons) == 0
	return r
}
func tradeQueryDenied() error  { return errors.New(ErrPermissionDenied) }
func tradeQueryInvalid() error { return errors.New(ErrInvalidArgument) }

type tradeQueryAccess struct {
	caller       *Identity
	order        *TradeOrder
	party, admin bool
	scopes       map[string]bool
}

func authorizeTradeQuery(order string) (*tradeQueryAccess, error) {
	if validateID(order) != nil {
		return nil, tradeQueryInvalid()
	}
	c, e := getCallerIdentity()
	if e != nil {
		return nil, e
	}
	o, e := loadOrder(order)
	if e != nil {
		return nil, e
	}
	a := &tradeQueryAccess{caller: c, order: o, scopes: map[string]bool{}}
	switch c.Role {
	case RoleExporter:
		e = requireOrderExporter(c, o)
	case RoleImporter:
		e = requireOrderImporter(c, o)
	case RoleCarrier:
		e = requireOrderCarrier(c, o)
	case RoleBank:
		e = requireOrderBank(c, o)
	case RoleCustoms, RoleInspector:
		for _, scope := range []string{ScopeCargoInspection, ScopeOriginCertification, ScopeCustomsReview, ScopeCustomsRelease} {
			if tradeScopeRole(scope) != c.Role {
				continue
			}
			g, ok, e := loadTradeRegulatoryGrant(order, c.IdentityID, scope)
			if e != nil {
				return nil, e
			}
			a.scopes[scope] = ok && g.Status == TradeGrantActive
		}
		return a, nil
	case RoleAdmin:
		_, e = requireAdminIdentity()
		if e != nil {
			return nil, e
		}
		a.admin = true
		return a, nil
	default:
		return nil, tradeQueryDenied()
	}
	if e != nil {
		return nil, e
	}
	a.party = true
	return a, nil
}
func (a *tradeQueryAccess) has(scope string) bool { return a.scopes[scope] }
func (a *tradeQueryAccess) anyScope() bool {
	for _, ok := range a.scopes {
		if ok {
			return true
		}
	}
	return false
}
func tradeQueryCV(o *TradeOrder, cv int64) (int64, error) {
	if cv == 0 {
		cv = o.Version
	}
	if cv < 1 || cv > o.Version {
		return 0, errors.New(ErrVersionNotFound)
	}
	if _, e := tradeContract(o, cv); e != nil {
		return 0, e
	}
	return cv, nil
}
func tradeQueryHash(q TradeQueryRequest, file, data string) (interface{}, error) {
	kind := q.HashType
	if kind == "" {
		if q.DataHash != "" {
			kind = "DATA"
		} else {
			kind = "FILE"
		}
	}
	provided := q.Hash
	stored := file
	if kind == "FILE" {
		if provided == "" {
			provided = q.FileHash
		}
		if q.DataHash != "" || q.Hash != "" && q.FileHash != "" {
			return nil, tradeQueryInvalid()
		}
	} else if kind == "DATA" {
		stored = data
		if provided == "" {
			provided = q.DataHash
		}
		if q.FileHash != "" || q.Hash != "" && q.DataHash != "" {
			return nil, tradeQueryInvalid()
		}
	} else {
		return nil, tradeQueryInvalid()
	}
	provided = strings.ToLower(provided)
	if stored == "" || validatePDFHash(provided) != nil {
		return nil, tradeQueryInvalid()
	}
	return map[string]interface{}{"hash_type": kind, "stored_hash": stored, "provided_hash": provided, "matched": provided == stored}, nil
}
func tradeQueryHistory(key, kind, id string, o *TradeOrder, cv, rev int64) (interface{}, error) {
	var h TradeEntityHistory
	ok, e := readJSONState(key, versionField(id, rev), &h)
	if e != nil {
		return nil, e
	}
	if !ok || h.Timestamp <= 0 || validatePDFHash(h.NewDataHash) != nil {
		return nil, tradeCorrupted()
	}
	p, e := checkTradeHistory(key, kind, id, o.OrderID, cv, rev, h.NewStatus, h.NewDataHash, h.Timestamp)
	if e != nil {
		return nil, e
	}
	if _, e = checkTradeHistoryPredecessor(key, p); e != nil {
		return nil, e
	}
	return p, nil
}
func queryTradeShipment(o *TradeOrder, id string) (*BLContext, *Shipment, error) {
	b, e := loadOrderBLContext(o)
	if e != nil {
		return nil, nil, e
	}
	s, e := loadOrderShipmentContext(o, b.BL)
	if e != nil {
		return nil, nil, e
	}
	if id != "" && id != s.ShipmentID {
		return nil, nil, errors.New(ErrShipmentNotFound)
	}
	return b, s, nil
}
func tradeShipmentSummary(o *TradeOrder, b *BLContext, s *Shipment) interface{} {
	return map[string]interface{}{"order_id": o.OrderID, "contract_version": o.Version, "shipment_id": s.ShipmentID, "status": s.Status, "goods_name": o.GoodsName, "quantity": o.Quantity, "quantity_unit": o.QuantityUnit, "vessel_name": b.Effective.VesselName, "voyage_no": b.Effective.VoyageNo, "port_of_loading": b.Effective.PortOfLoading, "port_of_discharge": b.Effective.PortOfDischarge, "on_board_date": b.Effective.OnBoardDate, "departed_at": s.DepartedAt, "arrived_at": s.ArrivedAt, "delivered_at": s.DeliveredAt, "container_numbers": b.Effective.ContainerNumbers, "seal_numbers": b.Effective.SealNumbers}
}
func queryShipmentEvent(s *Shipment, b *BillOfLading, q TradeQueryRequest) (*ShipmentEvent, error) {
	n := q.Sequence
	if q.EventID != "" {
		var loc ShipmentEventLocator
		ok, e := readJSONState(KeyShipmentEventUnique, q.EventID, &loc)
		if e != nil {
			return nil, e
		}
		if !ok || loc.ShipmentID != s.ShipmentID {
			return nil, errors.New(ErrVersionNotFound)
		}
		if n != 0 && n != loc.Sequence {
			return nil, tradeQueryInvalid()
		}
		n = loc.Sequence
	}
	if n < 1 || n > s.EventCount {
		return nil, errors.New(ErrVersionNotFound)
	}
	h, e := loadShipmentEvent(s, b, n)
	if e != nil {
		return nil, e
	}
	if e = checkShipmentEventPredecessor(s, b, h); e != nil {
		return nil, e
	}
	if q.EventID != "" && h.EventID != q.EventID {
		return nil, tradeCorrupted()
	}
	return h, nil
}
func queryInspectionDetail(o *TradeOrder, id string) (*InspectionApplication, *InspectionReport, error) {
	a, e := loadInspection(o, id)
	if e != nil {
		return nil, nil, e
	}
	b, s, e := queryTradeShipment(o, a.ShipmentID)
	if e != nil {
		return nil, nil, tradeSpecializedLinked(e)
	}
	if a.BLID != b.BL.BLID || a.ContractVersion != s.ContractVersion || s.ArrivedAt <= 0 || a.AppliedAt < s.ArrivedAt {
		return nil, nil, tradeCorrupted()
	}
	if a.ReportID == "" {
		return a, nil, nil
	}
	r, e := loadInspectionReport(o, a, b.BL, s)
	return a, r, e
}
func queryTradeOrigin(o *TradeOrder, q TradeQueryRequest) (*OriginCertificate, *OriginVersion, error) {
	cv := q.ContractVersion
	if q.OriginID != "" {
		var raw OriginCertificate
		ok, e := readJSONState(KeyOrigin, q.OriginID, &raw)
		if e != nil {
			return nil, nil, e
		}
		if !ok || raw.OrderID != o.OrderID {
			return nil, nil, errors.New(ErrOriginNotFound)
		}
		if cv != 0 && cv != raw.ContractVersion {
			return nil, nil, tradeQueryInvalid()
		}
		cv = raw.ContractVersion
	}
	cv, e := tradeQueryCV(o, cv)
	if e != nil {
		return nil, nil, e
	}
	c, v, e := loadOrderOriginContext(o, cv)
	if e != nil {
		return nil, nil, e
	}
	if q.OriginID != "" && q.OriginID != c.OriginID {
		return nil, nil, tradeCorrupted()
	}
	return c, v, nil
}
func queryTradeCustoms(o *TradeOrder, q TradeQueryRequest) (*CustomsDeclaration, *CustomsVersion, error) {
	cv := q.ContractVersion
	if q.DeclarationID != "" {
		var raw CustomsDeclaration
		ok, e := readJSONState(KeyCustoms, q.DeclarationID, &raw)
		if e != nil {
			return nil, nil, e
		}
		if !ok || raw.OrderID != o.OrderID {
			return nil, nil, errors.New(ErrCustomsNotFound)
		}
		if cv != 0 && cv != raw.ContractVersion {
			return nil, nil, tradeQueryInvalid()
		}
		cv = raw.ContractVersion
	}
	cv, e := tradeQueryCV(o, cv)
	if e != nil {
		return nil, nil, e
	}
	c, v, e := loadOrderCustomsContext(o, cv)
	if e != nil {
		return nil, nil, e
	}
	if q.DeclarationID != "" && q.DeclarationID != c.DeclarationID {
		return nil, nil, tradeCorrupted()
	}
	if c.Status == CustomsReleased {
		if _, e = loadCustomsReleaseContext(o); e != nil {
			return nil, nil, tradeSpecializedLinked(e)
		}
	}
	return c, v, nil
}

// 生成原产地证监管查询视图
func originRegulatoryView(v *OriginVersion) interface{} {
	return map[string]interface{}{"origin_id": v.OriginID, "order_id": v.OrderID, "contract_version": v.ContractVersion, "version": v.Version, "goods_name": v.GoodsName, "quantity": v.Quantity, "quantity_unit": v.QuantityUnit, "origin_country": v.OriginCountry, "origin_criterion": v.OriginCriterion, "origin_statement": v.OriginStatement, "issued_at": v.CreatedAt, "file": v.DocumentFile, "data_hash": v.DataHash}
}
func customsRegulatoryView(v *CustomsVersion) interface{} {
	return map[string]interface{}{"declaration_id": v.DeclarationID, "order_id": v.OrderID, "contract_version": v.ContractVersion, "version": v.Version, "goods_name": v.GoodsName, "quantity": v.Quantity, "quantity_unit": v.QuantityUnit, "amount": v.Amount, "currency": v.Currency, "origin_country": v.OriginCountry, "hs_code": v.HSCode, "port_of_loading": v.PortOfLoading, "port_of_discharge": v.PortOfDischarge, "bl_ref": v.BLRef, "declaration_place": v.DeclarationPlace, "declaration_remarks": v.DeclarationRemarks, "file": v.DocumentFile, "data_hash": v.DataHash, "approved_at": v.CreatedAt}
}
func inspectionRegulatoryView(r *InspectionReport) interface{} {
	return map[string]interface{}{"report_id": r.ReportID, "inspection_id": r.InspectionID, "order_id": r.OrderID, "contract_version": r.ContractVersion, "shipment_id": r.ShipmentID, "goods_name": r.GoodsName, "quantity_unit": r.QuantityUnit, "expected_quantity": r.ExpectedQuantity, "inspected_quantity": r.InspectedQuantity, "result": r.Result, "inspection_time": r.InspectionTime, "inspection_place": r.InspectionPlace, "findings": r.Findings, "file": r.DocumentFile, "data_hash": r.DataHash}
}
func releaseRegulatoryView(r *CustomsRelease) interface{} {
	return map[string]interface{}{"release_id": r.ReleaseID, "order_id": r.OrderID, "contract_version": r.ContractVersion, "shipment_id": r.ShipmentID, "bl_ref": r.BLRef, "report_id": r.ReportID, "origin_ref": r.OriginRef, "declaration_ref": r.DeclarationRef, "released_at": r.ReleasedAt, "release_place": r.ReleasePlace, "data_hash": r.DataHash}
}
func (c *CrossBorderTradeContract) tradeQuery(m string) protogo.Response {
	r, e := executeTradeQuery(m)
	if e != nil {
		return sdk.Error(e.Error())
	}
	return documentQueryResponse(r)
}
func executeTradeQuery(m string) (interface{}, error) {
	var q TradeQueryRequest
	if e := decodeRequest(&q); e != nil {
		return nil, e
	}
	a, e := authorizeTradeQuery(q.OrderID)
	if e != nil {
		if e.Error() == ErrPermissionDenied {
			return nil, errors.New(ErrOrderNotFound)
		}
		return nil, e
	}
	o := a.order
	limit, e := normalizeQueryLimit(q.Limit)
	if e != nil {
		return nil, e
	}
	for _, id := range []string{q.ShipmentID, q.EventID, q.InspectionID, q.ReportID, q.OriginID, q.DeclarationID, q.ApplicationID, q.ReleaseID, q.DeliveryID, q.IdentityID} {
		if id != "" && validateID(id) != nil {
			return nil, tradeQueryInvalid()
		}
	}
	switch m {
	case "GetTradeRegulatoryAccess", "GetTradeRegulatoryHistory", "ListTradeRegulatoryAccess":
		return queryTradeGrants(a, q, m, limit)
	case "GetTradeFulfillmentStatus", "GetDeliveryEligibility":
		if !a.party {
			return nil, tradeQueryDenied()
		}
		x, e := loadTradeFulfillmentContext(o)
		if e != nil {
			return nil, e
		}
		r := tradeFulfillmentStatus(x)
		if m == "GetDeliveryEligibility" {
			return map[string]interface{}{"order_id": o.OrderID, "is_delivery_eligible": r.IsDeliveryEligible, "blocking_reasons": r.BlockingReasons}, nil
		}
		return r, nil
	case "GetShipment", "GetShipmentByOrder", "GetShipmentEvent", "ListShipmentEvents", "VerifyShipmentEvidenceHash":
		if !a.party && (!a.anyScope() || (m != "GetShipment" && m != "GetShipmentByOrder")) {
			return nil, tradeQueryDenied()
		}
		if m == "GetShipment" && q.ShipmentID == "" {
			return nil, tradeQueryInvalid()
		}
		b, s, e := queryTradeShipment(o, q.ShipmentID)
		if e != nil {
			return nil, e
		}
		switch m {
		case "GetShipment", "GetShipmentByOrder":
			if !a.party {
				return tradeShipmentSummary(o, b, s), nil
			}
			return s, nil
		case "ListShipmentEvents":
			return lcNumberPage(q.StartSequence, s.EventCount, limit, "sequence", func(n int64) (interface{}, error) { return queryShipmentEvent(s, b.BL, TradeQueryRequest{Sequence: n}) })
		default:
			h, e := queryShipmentEvent(s, b.BL, q)
			if e != nil {
				return nil, e
			}
			if m == "GetShipmentEvent" {
				return h, nil
			}
			if h.Evidence == nil {
				return nil, tradeQueryInvalid()
			}
			return tradeQueryHash(q, h.Evidence.FileHash, "")
		}
	case "GetInspection", "GetInspectionReport", "ListInspections", "GetInspectionHistory", "VerifyInspectionReportHash":
		return queryTradeInspections(a, q, m, limit)
	case "GetOriginCertificate", "GetOriginByOrder", "GetOriginVersion", "ListOriginVersions", "GetOriginApplication", "ListOriginApplications", "GetOriginHistory", "VerifyOriginHash":
		return queryTradeOrigins(a, q, m, limit)
	case "GetCustomsDeclaration", "GetCustomsByOrder", "GetCustomsVersion", "ListCustomsVersions", "GetCustomsApplication", "ListCustomsApplications", "GetCustomsHistory", "VerifyCustomsHash", "GetCustomsRelease":
		return queryTradeCustomsRecords(a, q, m, limit)
	case "GetDeliveryReceipt", "GetDeliveryByOrder", "VerifyDeliveryHash":
		if !a.party {
			return nil, tradeQueryDenied()
		}
		x, e := loadTradeFulfillmentContext(o)
		if e != nil {
			return nil, e
		}
		if x.Delivery == nil || q.DeliveryID != "" && q.DeliveryID != x.Delivery.DeliveryID {
			return nil, errors.New(ErrDeliveryNotFound)
		}
		if m != "GetDeliveryByOrder" && q.DeliveryID == "" {
			return nil, tradeQueryInvalid()
		}
		if m == "VerifyDeliveryHash" {
			return tradeQueryHash(q, x.Delivery.FileHash, x.Delivery.DataHash)
		}
		return x.Delivery, nil
	}
	return nil, errors.New(ErrInvalidMethod)
}
func queryTradeInspections(a *tradeQueryAccess, q TradeQueryRequest, m string, limit int64) (interface{}, error) {
	o := a.order
	if !a.party && !a.has(ScopeCargoInspection) && !a.has(ScopeCustomsRelease) {
		return nil, tradeQueryDenied()
	}
	if m == "ListInspections" {
		if !a.party {
			return nil, tradeQueryDenied()
		}
		cv, e := tradeQueryCV(o, q.ContractVersion)
		if e != nil {
			return nil, e
		}
		return lcIndexPage(KeyInspectionIndex, versionField(o.OrderID, cv), q.Cursor, limit, func(id string) (interface{}, error) {
			x, r, e := queryInspectionDetail(o, id)
			if e != nil {
				return nil, tradeSpecializedLinked(e)
			}
			if x.ContractVersion != cv {
				return nil, tradeCorrupted()
			}
			return map[string]interface{}{"application": x, "report": r}, nil
		})
	}
	id := q.InspectionID
	if q.ReportID != "" {
		var r InspectionReport
		ok, e := readJSONState(KeyInspectionReport, q.ReportID, &r)
		if e != nil {
			return nil, e
		}
		if !ok || r.OrderID != o.OrderID {
			return nil, errors.New(ErrInspectionNotFound)
		}
		if id != "" && id != r.InspectionID {
			return nil, tradeQueryInvalid()
		}
		id = r.InspectionID
	}
	if validateID(id) != nil {
		return nil, tradeQueryInvalid()
	}
	x, r, e := queryInspectionDetail(o, id)
	if e != nil {
		return nil, e
	}
	own := a.has(ScopeCargoInspection) && x.InspectorID == a.caller.IdentityID
	release := a.has(ScopeCustomsRelease) && r != nil && r.Result == InspectionPassed
	if !a.party && !own && !release {
		return nil, tradeQueryDenied()
	}
	if q.ReportID != "" && (r == nil || q.ReportID != r.ReportID) {
		return nil, tradeCorrupted()
	}
	switch m {
	case "GetInspection":
		if !a.party {
			if !own {
				return inspectionRegulatoryView(r), nil
			}
			var report interface{}
			if r != nil {
				report = inspectionOwnReportView(r)
			}
			return map[string]interface{}{"application": inspectionApplicationView(x), "report": report}, nil
		}
		return map[string]interface{}{"application": x, "report": r}, nil
	case "GetInspectionHistory":
		if !a.party {
			return nil, tradeQueryDenied()
		}
		return lcNumberPage(q.StartRevision, x.Revision, limit, "revision", func(n int64) (interface{}, error) {
			return tradeQueryHistory(KeyInspectionHistory, "INSPECTION", id, o, x.ContractVersion, n)
		})
	}
	if r == nil {
		return nil, errors.New(ErrInspectionNotFound)
	}
	if m == "VerifyInspectionReportHash" {
		return tradeQueryHash(q, r.FileHash, "")
	}
	if !a.party {
		if own {
			return inspectionOwnReportView(r), nil
		}
		return inspectionRegulatoryView(r), nil
	}
	return r, nil
}
func queryTradeOrigins(a *tradeQueryAccess, q TradeQueryRequest, m string, limit int64) (interface{}, error) {
	o := a.order
	if !a.party && !a.has(ScopeOriginCertification) && !a.has(ScopeCustomsReview) && !a.has(ScopeCustomsRelease) {
		return nil, tradeQueryDenied()
	}
	if m == "ListOriginApplications" {
		if !a.party {
			return nil, tradeQueryDenied()
		}
		cv, e := tradeQueryCV(o, q.ContractVersion)
		if e != nil {
			return nil, e
		}
		return lcIndexPage(KeyOriginIndex, versionField(o.OrderID, cv), q.Cursor, limit, func(id string) (interface{}, error) {
			x, e := loadOriginApplication(o, id)
			if e != nil {
				return nil, tradeSpecializedLinked(e)
			}
			if x.ContractVersion != cv {
				return nil, tradeCorrupted()
			}
			return x, nil
		})
	}
	if m == "GetOriginApplication" || m == "GetOriginHistory" && q.ApplicationID != "" {
		if validateID(q.ApplicationID) != nil {
			return nil, tradeQueryInvalid()
		}
		x, e := loadOriginApplication(o, q.ApplicationID)
		if e != nil {
			return nil, e
		}
		if !a.party && (!a.has(ScopeOriginCertification) || x.InspectorID != a.caller.IdentityID) {
			return nil, tradeQueryDenied()
		}
		if m == "GetOriginApplication" {
			if !a.party {
				return originApplicationView(x), nil
			}
			return x, nil
		}
		if !a.party {
			return nil, tradeQueryDenied()
		}
		return lcNumberPage(q.StartRevision, x.Revision, limit, "revision", func(n int64) (interface{}, error) {
			return tradeQueryHistory(KeyOriginAppHistory, "ORIGIN_APPLICATION", x.ApplicationID, o, x.ContractVersion, n)
		})
	}
	if m == "GetOriginCertificate" && q.OriginID == "" {
		return nil, tradeQueryInvalid()
	}
	c, v, e := queryTradeOrigin(o, q)
	if e != nil {
		return nil, e
	}
	d, e := loadDocument(c.DocumentID)
	if e != nil {
		return nil, tradeSpecializedLinked(e)
	}
	read := func(n int64) (*OriginVersion, error) {
		if n < 1 || n > c.Version {
			return nil, errors.New(ErrVersionNotFound)
		}
		v, _, e := checkOriginDocumentVersion(o, c, d, n)
		return v, e
	}
	switch m {
	case "ListOriginVersions":
		if !a.party {
			return nil, tradeQueryDenied()
		}
		return lcNumberPage(q.StartVersion, c.Version, limit, "version", func(n int64) (interface{}, error) { return read(n) })
	case "GetOriginHistory":
		if !a.party {
			return nil, tradeQueryDenied()
		}
		return lcNumberPage(q.StartRevision, c.Revision, limit, "revision", func(n int64) (interface{}, error) {
			return tradeQueryHistory(KeyOriginHistory, "ORIGIN", c.OriginID, o, c.ContractVersion, n)
		})
	case "GetOriginVersion", "VerifyOriginHash":
		v, e = read(q.Version)
		if e != nil {
			return nil, e
		}
	}
	if !a.party {
		own := a.has(ScopeOriginCertification) && v.IssuerID == a.caller.IdentityID
		customs := (a.has(ScopeCustomsReview) || a.has(ScopeCustomsRelease)) && c.ContractVersion == o.Version && v.Version == c.Version
		if !own && !customs {
			return nil, tradeQueryDenied()
		}
	}
	if m == "VerifyOriginHash" {
		return tradeQueryHash(q, v.FileHash, v.DataHash)
	}
	if !a.party {
		return originRegulatoryView(v), nil
	}
	if m == "GetOriginVersion" {
		return map[string]interface{}{"version": v, "is_effective": v.Version == c.Version}, nil
	}
	return map[string]interface{}{"certificate": c, "effective_version": v, "is_current_contract": c.ContractVersion == o.Version}, nil
}
func queryTradeCustomsRecords(a *tradeQueryAccess, q TradeQueryRequest, m string, limit int64) (interface{}, error) {
	o := a.order
	if !a.party && !a.has(ScopeCustomsReview) && !a.has(ScopeCustomsRelease) {
		return nil, tradeQueryDenied()
	}
	if m == "GetCustomsRelease" {
		if !a.party && !a.has(ScopeCustomsRelease) {
			return nil, tradeQueryDenied()
		}
		r, e := loadCustomsReleaseContext(o)
		if e != nil {
			return nil, e
		}
		if q.ReleaseID != "" && q.ReleaseID != r.ReleaseID {
			return nil, errors.New(ErrCustomsReleaseRequired)
		}
		if !a.party {
			return releaseRegulatoryView(r), nil
		}
		return r, nil
	}
	if m == "ListCustomsApplications" {
		if !a.party {
			return nil, tradeQueryDenied()
		}
		cv, e := tradeQueryCV(o, q.ContractVersion)
		if e != nil {
			return nil, e
		}
		return lcIndexPage(KeyCustomsIndex, versionField(o.OrderID, cv), q.Cursor, limit, func(id string) (interface{}, error) {
			x, e := loadCustomsApplication(o, id)
			if e != nil {
				return nil, tradeSpecializedLinked(e)
			}
			if x.ContractVersion != cv {
				return nil, tradeCorrupted()
			}
			return x, nil
		})
	}
	if m == "GetCustomsApplication" || m == "GetCustomsHistory" && q.ApplicationID != "" {
		if validateID(q.ApplicationID) != nil {
			return nil, tradeQueryInvalid()
		}
		x, e := loadCustomsApplication(o, q.ApplicationID)
		if e != nil {
			return nil, e
		}
		if !a.party && (!a.has(ScopeCustomsReview) || x.CustomsID != a.caller.IdentityID) {
			return nil, tradeQueryDenied()
		}
		if m == "GetCustomsApplication" {
			if !a.party {
				return customsApplicationView(x), nil
			}
			return x, nil
		}
		if !a.party {
			return nil, tradeQueryDenied()
		}
		return lcNumberPage(q.StartRevision, x.Revision, limit, "revision", func(n int64) (interface{}, error) {
			return tradeQueryHistory(KeyCustomsAppHistory, "CUSTOMS_APPLICATION", x.ApplicationID, o, x.ContractVersion, n)
		})
	}
	if m == "GetCustomsDeclaration" && q.DeclarationID == "" {
		return nil, tradeQueryInvalid()
	}
	c, v, e := queryTradeCustoms(o, q)
	if e != nil {
		return nil, e
	}
	d, e := loadDocument(c.DocumentID)
	if e != nil {
		return nil, tradeSpecializedLinked(e)
	}
	read := func(n int64) (*CustomsVersion, error) {
		if n < 1 || n > c.Version {
			return nil, errors.New(ErrVersionNotFound)
		}
		v, _, e := checkCustomsDocumentVersion(o, c, d, n)
		return v, e
	}
	switch m {
	case "ListCustomsVersions":
		if !a.party {
			return nil, tradeQueryDenied()
		}
		return lcNumberPage(q.StartVersion, c.Version, limit, "version", func(n int64) (interface{}, error) { return read(n) })
	case "GetCustomsHistory":
		if !a.party {
			return nil, tradeQueryDenied()
		}
		return lcNumberPage(q.StartRevision, c.Revision, limit, "revision", func(n int64) (interface{}, error) {
			return tradeQueryHistory(KeyCustomsHistory, "CUSTOMS", c.DeclarationID, o, c.ContractVersion, n)
		})
	case "GetCustomsVersion", "VerifyCustomsHash":
		v, e = read(q.Version)
		if e != nil {
			return nil, e
		}
	}
	if !a.party {
		own := a.has(ScopeCustomsReview) && v.ReviewerID == a.caller.IdentityID
		release := a.has(ScopeCustomsRelease) && v.Version == c.Version && c.ContractVersion == o.Version
		if !own && !release {
			return nil, tradeQueryDenied()
		}
	}
	if m == "VerifyCustomsHash" {
		return tradeQueryHash(q, v.FileHash, v.DataHash)
	}
	if !a.party {
		return customsRegulatoryView(v), nil
	}
	if m == "GetCustomsVersion" {
		return map[string]interface{}{"version": v, "is_effective": v.Version == c.Version}, nil
	}
	b, e := loadOrderBLContext(o)
	if e != nil {
		return nil, e
	}
	return map[string]interface{}{"declaration": c, "effective_version": v, "is_current_bl_version": v.BLRef == tradeBLRef(b.Effective)}, nil
}
func queryTradeGrants(a *tradeQueryAccess, q TradeQueryRequest, m string, limit int64) (interface{}, error) {
	o := a.order
	if m == "ListTradeRegulatoryAccess" {
		if !a.admin {
			return nil, tradeQueryDenied()
		}
		return listTradeGrants(o, q.Cursor, limit)
	}
	if !a.admin && a.caller.IdentityID != q.IdentityID {
		return nil, tradeQueryDenied()
	}
	if validateID(q.IdentityID) != nil || tradeScopeRole(q.Scope) == "" {
		return nil, tradeQueryInvalid()
	}
	g, ok, e := loadTradeRegulatoryGrant(o.OrderID, q.IdentityID, q.Scope)
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, errors.New(ErrTradeRegulatoryAccessRequired)
	}
	if m == "GetTradeRegulatoryAccess" {
		return g, nil
	}
	return lcNumberPage(q.StartRevision, g.Revision, limit, "revision", func(n int64) (interface{}, error) { return readTradeGrantHistory(o.OrderID, q.IdentityID, q.Scope, n) })
}
func listTradeGrants(o *TradeOrder, cursor string, limit int64) (interface{}, error) {
	valid := func(s string) (string, string, bool) {
		p := strings.Split(s, ":")
		if len(p) != 2 || validateID(p[0]) != nil || tradeScopeRole(p[1]) == "" {
			return "", "", false
		}
		return p[0], p[1], true
	}
	if cursor != "" {
		if _, _, ok := valid(cursor); !ok {
			return nil, tradeQueryInvalid()
		}
	}
	prefix := o.OrderID + ":"
	it, e := newLogicalIterator(KeyTradeRegulatoryIndex, prefix+cursor, o.OrderID+";")
	if e != nil {
		return nil, errors.New(ErrStateRead)
	}
	items := make([]*TradeRegulatoryGrant, 0)
	next := ""
	more := false
	var failure error
	for it.HasNext() {
		k, f, raw, e := it.Next()
		if e != nil {
			failure = logicalIteratorReadError(e)
			break
		}
		s := strings.TrimPrefix(f, prefix)
		id, scope, ok := valid(s)
		var stored string
		if k != KeyTradeRegulatoryIndex || !strings.HasPrefix(f, prefix) || !ok || json.Unmarshal(raw, &stored) != nil || stored != id {
			failure = tradeCorrupted()
			break
		}
		if s <= cursor {
			continue
		}
		g, found, e := loadTradeRegulatoryGrant(o.OrderID, id, scope)
		if e != nil {
			failure = e
			break
		}
		if !found {
			failure = tradeCorrupted()
			break
		}
		if int64(len(items)) == limit {
			more = true
			break
		}
		items = append(items, g)
		next = s
	}
	closed, e := it.Close()
	if failure != nil {
		return nil, failure
	}
	if e != nil || !closed {
		return nil, errors.New(ErrStateRead)
	}
	if !more {
		next = ""
	}
	return map[string]interface{}{"items": items, "has_more": more, "next_cursor": next}, nil
}
