package main

import (
	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
	"errors"
)

type PresentationQueryRequest struct {
	OrderID        string `json:"order_id"`
	PresentationID string `json:"presentation_id"`
	SettlementID   string `json:"settlement_id"`
	StartRevision  int64  `json:"start_revision"`
	Cursor         string `json:"cursor"`
	Limit          int64  `json:"limit"`
	FileHash       string `json:"file_hash"`
	DataHash       string `json:"data_hash"`
}
type BusinessEligibilityResult struct {
	OrderID         string   `json:"order_id"`
	Eligible        bool     `json:"eligible"`
	BlockingReasons []string `json:"blocking_reasons"`
}

func eligibilityResult(o *TradeOrder, reasons ...string) BusinessEligibilityResult {
	if reasons == nil {
		reasons = []string{}
	}
	return BusinessEligibilityResult{o.OrderID, len(reasons) == 0, reasons}
}
func presentationEligibilityError(o *TradeOrder, e error) (BusinessEligibilityResult, error) {
	if e == nil {
		return eligibilityResult(o), nil
	}
	switch e.Error() {
	case ErrPresentationBasisStale, ErrLCBeneficiaryNotAccepted, ErrPendingLCAmendment, ErrInvalidPresentationStatus, ErrInvalidPresentationTime, ErrLCExpired, ErrLCShipmentDeadlineExceeded, ErrLCPresentationDeadlineExceeded, ErrPresentationDocumentRequired, ErrInvalidCommercialInvoice, ErrSettlementAlreadyExists:
		code := e.Error()
		if len(code) > 4 && code[:4] == "ERR_" {
			code = code[4:]
		}
		return eligibilityResult(o, code), nil
	default:
		return eligibilityResult(o), e
	}
}
func settlementByOrder(o *TradeOrder) (*SettlementReceipt, error) {
	if !o.LCOpened {
		if e := blAbsent(KeyOrderLCUnique, o.OrderID, ErrStateCorrupted); e != nil {
			return nil, e
		}
		for _, k := range []string{KeySettlementUniqueOrder, KeySettlementFinality} {
			if e := blAbsent(k, o.OrderID, ErrStateCorrupted); e != nil {
				return nil, e
			}
		}
		return nil, nil
	}
	l, _, e := loadOrderLCContext(o)
	if e != nil {
		return nil, e
	}
	return loadOrderSettlementContext(o, l.LCID)
}
func privatePresentation(a *LCPresentation) bool {
	return a.SubmittedAt == 0 && (a.Status == PresentationStatusDraft || a.Status == PresentationStatusWithdrawn)
}
func visiblePresentation(o *TradeOrder, id string, exporter bool) (*LCPresentation, error) {
	if validateID(id) != nil {
		return nil, errors.New(ErrInvalidArgument)
	}
	if !exporter {
		var a LCPresentation
		ok, e := readJSONState(KeyLCPresentation, id, &a)
		if e != nil {
			return nil, e
		}
		if !ok || a.OrderID != o.OrderID || privatePresentation(&a) {
			return nil, errors.New(ErrPresentationNotFound)
		}
	}
	return loadLCPresentation(o, id)
}
func queryPresentationEligibility(o *TradeOrder, a *LCPresentation, settle bool, now int64) (BusinessEligibilityResult, error) {
	if o.Status != OrderStatusConfirmed {
		return eligibilityResult(o, "ORDER_NOT_CONFIRMED"), nil
	}
	r, e := settlementByOrder(o)
	if e != nil {
		return eligibilityResult(o), e
	}
	if r != nil {
		return eligibilityResult(o, "ALREADY_SETTLED"), nil
	}
	if !o.LCOpened {
		return eligibilityResult(o, "LC_NOT_ISSUED"), nil
	}
	b, e := loadOrderBLContext(o)
	if e != nil {
		if e.Error() == ErrBLNotFound && !o.BLIssued {
			return eligibilityResult(o, "BL_NOT_ISSUED"), nil
		}
		return eligibilityResult(o), e
	}
	if now < o.UpdatedAt {
		return presentationEligibilityError(o, presentationErr(ErrInvalidPresentationTime))
	}
	if a == nil {
		return eligibilityResult(o, "PRESENTATION_NOT_CREATED"), nil
	}
	if b.BL.TransferCount != 1 || b.BL.HolderID != o.BankID {
		return eligibilityResult(o, "BL_NOT_HELD_BY_BANK"), nil
	}
	if settle {
		if a.Status != PresentationStatusPending {
			return eligibilityResult(o, "PRESENTATION_NOT_SUBMITTED"), nil
		}
		s, e := readPresentationSnapshot(a)
		if e != nil {
			return eligibilityResult(o), e
		}
		return presentationEligibilityError(o, requireSettlementEligibility(o, a, s, b, now))
	}
	if a.Status != PresentationStatusDraft {
		return eligibilityResult(o, "PRESENTATION_NOT_DRAFT"), nil
	}
	_, e = requirePresentationEligibility(o, a, b, now)
	return presentationEligibilityError(o, e)
}
func completionEligibility(x *TradeFulfillmentContext) BusinessEligibilityResult {
	if x.Completion != nil {
		return eligibilityResult(x.Order, "ALREADY_COMPLETED")
	}
	r := deliveryBlockingReasons(x)
	if x.Delivery == nil {
		r = append(r, "DELIVERY_NOT_COMPLETED")
	}
	return eligibilityResult(x.Order, r...)
}
func lifecycleView(o *TradeOrder, carrier, exporter bool) (interface{}, error) {
	x, e := loadTradeFulfillmentContext(o)
	if e != nil {
		return nil, e
	}
	if carrier {
		return map[string]interface{}{"order_id": o.OrderID, "is_settled": x.Settlement != nil, "is_bl_transferred": x.BL != nil && x.BL.BL.TransferCount == 2, "is_bl_surrendered": x.BL != nil && (x.BL.BL.Status == BLStatusSurrendered || x.BL.BL.Status == BLStatusDelivered), "is_delivered": x.Delivery != nil, "is_order_completed": x.Completion != nil}, nil
	}
	f := tradeFulfillmentStatus(x)
	r := map[string]interface{}{"order_id": o.OrderID, "order_status": o.Status, "contract_version": o.Version, "shipment_status": f.ShipmentStatus, "inspection_status": f.InspectionStatus, "origin_status": f.OriginStatus, "customs_status": f.CustomsStatus, "bl_status": f.BLStatus, "is_customs_released": f.IsCustomsReleased, "is_delivered": f.IsDelivered, "is_order_completed": x.Completion != nil, "can_deliver": f.IsDeliveryEligible, "can_complete": completionEligibility(x).Eligible, "settlement_status": "NOT_SETTLED", "presentation_status": "", "lc_status": "", "lc_beneficiary_status": "", "bl_confirmation_status": "", "bl_transfer_count": int64(0), "can_submit_presentation": false, "can_settle": false, "can_transfer_bl_to_importer": false}
	if o.LCOpened {
		l, _, e := loadOrderLCContext(o)
		if e != nil {
			return nil, e
		}
		r["lc_status"] = l.Status
		r["lc_beneficiary_status"] = l.BeneficiaryStatus
	}
	if x.BL != nil {
		b := x.BL.BL
		r["bl_confirmation_status"] = b.ConfirmationStatus
		r["bl_transfer_count"] = b.TransferCount
		r["can_transfer_bl_to_importer"] = o.Status == OrderStatusConfirmed && b.Status == BLStatusIssued && b.TransferCount == 1 && b.HolderID == o.BankID && b.ConfirmationStatus == BLConfirmationAccepted && blPendingError(b) == nil && x.Settlement != nil
	}
	if x.Settlement != nil {
		r["settlement_status"] = SettlementStatusSettled
		r["presentation_status"] = PresentationStatusApproved
	}
	if x.Completion != nil {
		r["completion"] = x.Completion
	}
	var a *LCPresentation
	if exporter {
		a, e = loadPendingPresentation(o)
	} else {
		id, ok, err := lcIndex(KeyContractPendingPresentation, versionField(o.OrderID, o.Version))
		if err != nil {
			return nil, err
		}
		if ok {
			var raw LCPresentation
			found, err := readJSONState(KeyLCPresentation, id, &raw)
			if err != nil {
				return nil, err
			}
			if !found || raw.OrderID != o.OrderID || raw.PresentationID != id || !presentationOpen(raw.Status) {
				return nil, tradeCorrupted()
			}
			if !privatePresentation(&raw) {
				a, e = loadPendingPresentation(o)
			}
		}
	}
	if e != nil {
		return nil, e
	}
	if a != nil && (exporter || a.SubmittedAt > 0) {
		r["presentation_status"] = a.Status
		tx, e := getTransactionInfo()
		if e != nil {
			return nil, e
		}
		if a.Status == PresentationStatusDraft {
			q, e := queryPresentationEligibility(o, a, false, tx.Timestamp)
			if e != nil {
				return nil, e
			}
			r["can_submit_presentation"] = q.Eligible
		} else {
			q, e := queryPresentationEligibility(o, a, true, tx.Timestamp)
			if e != nil {
				return nil, e
			}
			r["can_settle"] = q.Eligible
		}
	}
	return r, nil
}
func (c *CrossBorderTradeContract) queryPresentation(method string) protogo.Response {
	r, e := executePresentationQuery(method)
	if e != nil {
		return sdk.Error(e.Error())
	}
	return documentQueryResponse(r)
}
func executePresentationQuery(m string) (interface{}, error) {
	var q PresentationQueryRequest
	if e := decodeRequest(&q); e != nil {
		return nil, e
	}
	a, e := authorizeTradeQuery(q.OrderID)
	if e != nil {
		if m == "GetTradeLifecycleStatus" && e.Error() == ErrPermissionDenied {
			return nil, errors.New(ErrOrderNotFound)
		}
		return nil, e
	}
	if !a.party {
		return nil, errors.New(ErrOrderNotFound)
	}
	o := a.order
	if e = requireOrderReadPermission(a.caller, o); e != nil {
		return nil, e
	}
	carrier := a.caller.Role == RoleCarrier
	exporter := a.caller.Role == RoleExporter
	if carrier && m != "GetTradeLifecycleStatus" && m != "GetOrderCompletionEligibility" {
		return nil, tradeQueryDenied()
	}
	if m == "GetLCPresentationEligibility" && !exporter {
		return nil, tradeQueryDenied()
	}
	limit, e := normalizeQueryLimit(q.Limit)
	if e != nil {
		return nil, e
	}
	switch m {
	case "GetTradeLifecycleStatus":
		return lifecycleView(o, carrier, exporter)
	case "GetOrderCompletionEligibility":
		x, e := loadTradeFulfillmentContext(o)
		if e != nil {
			return nil, e
		}
		return completionEligibility(x), nil
	case "GetSettlement", "GetSettlementByOrder", "VerifySettlementHash":
		if m != "GetSettlementByOrder" && validateID(q.SettlementID) != nil {
			return nil, tradeQueryInvalid()
		}
		r, e := settlementByOrder(o)
		if e != nil {
			return nil, e
		}
		if r == nil || m != "GetSettlementByOrder" && r.SettlementID != q.SettlementID {
			return nil, errors.New(ErrSettlementNotFound)
		}
		if m == "VerifySettlementHash" {
			return tradeQueryHash(TradeQueryRequest{HashType: "DATA", DataHash: q.DataHash}, "", r.DataHash)
		}
		return r, nil
	case "ListLCPresentations":
		return lcIndexPage(KeyOrderPresentationIndex, o.OrderID, q.Cursor, limit, func(id string) (interface{}, error) {
			var raw LCPresentation
			ok, e := readJSONState(KeyLCPresentation, id, &raw)
			if e != nil {
				return nil, e
			}
			if !ok || raw.OrderID != o.OrderID || raw.PresentationID != id {
				return nil, tradeCorrupted()
			}
			if !exporter && privatePresentation(&raw) {
				return nil, nil
			}
			return loadLCPresentation(o, id)
		})
	case "GetLCPresentationEligibility":
		var v *LCPresentation
		if q.PresentationID == "" {
			v, e = loadPendingPresentation(o)
		} else {
			v, e = visiblePresentation(o, q.PresentationID, true)
		}
		if e != nil {
			return nil, e
		}
		tx, e := getTransactionInfo()
		if e != nil {
			return nil, e
		}
		return queryPresentationEligibility(o, v, false, tx.Timestamp)
	}
	v, e := visiblePresentation(o, q.PresentationID, exporter)
	if e != nil {
		return nil, e
	}
	switch m {
	case "GetLCPresentation":
		s, e := readPresentationSnapshot(v)
		if e != nil {
			return nil, e
		}
		return map[string]interface{}{"presentation": v, "snapshot": s}, nil
	case "GetLCPresentationHistory":
		start := q.StartRevision
		if !exporter {
			s, e := readPresentationSnapshot(v)
			if e != nil {
				return nil, e
			}
			if s == nil {
				return nil, tradeQueryDenied()
			}
			if start == 0 {
				start = s.SubmitRevision
			}
			if start < s.SubmitRevision {
				return nil, tradeQueryDenied()
			}
		}
		return lcNumberPage(start, v.Revision, limit, "revision", func(n int64) (interface{}, error) {
			var h LCPresentationHistory
			ok, e := readJSONState(KeyLCPresentationHistory, versionField(v.PresentationID, n), &h)
			if e != nil {
				return nil, e
			}
			if !ok {
				return nil, tradeCorrupted()
			}
			return h, nil
		})
	case "VerifyCommercialInvoiceHash":
		if v.Invoice == nil {
			return nil, errors.New(ErrPresentationDocumentRequired)
		}
		return tradeQueryHash(TradeQueryRequest{HashType: "FILE", FileHash: q.FileHash}, v.Invoice.FileHash, "")
	case "GetSettlementEligibility":
		tx, e := getTransactionInfo()
		if e != nil {
			return nil, e
		}
		return queryPresentationEligibility(o, v, true, tx.Timestamp)
	default:
		return nil, tradeQueryInvalid()
	}
}
