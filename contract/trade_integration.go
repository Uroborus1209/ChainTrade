package main

import "errors"

type TradeFulfillmentContext struct {
	Order             *TradeOrder
	Settlement        *SettlementReceipt
	Completion        *OrderCompletionRecord
	BL                *BLContext
	Shipment          *Shipment
	Inspection        *InspectionReport
	Origin            *OriginCertificate
	OriginEffective   *OriginVersion
	Customs           *CustomsDeclaration
	CustomsEffective  *CustomsVersion
	Release           *CustomsRelease
	Delivery          *DeliveryReceipt
	InspectionPending *InspectionApplication
	OriginPending     *OriginApplication
	CustomsPending    *CustomsApplication
}
type TradeDeliveryContext = TradeFulfillmentContext

func loadTradeFulfillmentContext(o *TradeOrder) (*TradeFulfillmentContext, error) {
	if o == nil {
		return nil, tradeCorrupted()
	}
	x := &TradeFulfillmentContext{Order: o}
	if o.Version < 1 {
		return x, auditOrderCompletion(x)
	}
	if _, e := tradeContract(o, o.Version); e != nil {
		return nil, e
	}
	var e error
	x.BL, e = loadOrderBLContext(o)
	if e != nil && e.Error() != ErrBLNotFound {
		return nil, e
	}
	if x.BL != nil {
		x.Shipment, e = loadOrderShipmentContext(o, x.BL.BL)
		if e != nil && e.Error() != ErrShipmentNotFound {
			return nil, e
		}
		if x.Shipment != nil {
			x.Inspection, e = loadPassedInspection(o, x.BL.BL, x.Shipment)
			if e != nil && e.Error() != ErrInspectionNotPassed {
				return nil, e
			}
		} else if e = blAbsent(KeyInspectionPassed, versionField(o.OrderID, o.Version), ErrStateCorrupted); e != nil {
			return nil, e
		}
	} else {
		for _, k := range []string{KeyShipmentUniqueOrder, KeyCustomsReleaseUnique, KeyDeliveryUniqueOrder} {
			if e = blAbsent(k, o.OrderID, ErrStateCorrupted); e != nil {
				return nil, e
			}
		}
		if e = blAbsent(KeyInspectionPassed, versionField(o.OrderID, o.Version), ErrStateCorrupted); e != nil {
			return nil, e
		}
	}
	x.Origin, x.OriginEffective, e = loadOrderOriginContext(o, o.Version)
	if e != nil && e.Error() != ErrOriginNotFound {
		return nil, e
	}
	x.Customs, x.CustomsEffective, e = loadOrderCustomsContext(o, o.Version)
	if e != nil && e.Error() != ErrCustomsNotFound {
		return nil, e
	}
	cf := versionField(o.OrderID, o.Version)
	if id, ok, e := tradeIndex(KeyInspectionPending, cf); e != nil {
		return nil, e
	} else if ok {
		a, e := loadInspection(o, id)
		if e != nil {
			return nil, tradeSpecializedLinked(e)
		}
		if a.ContractVersion != o.Version || a.Status != InspectionPending || x.Shipment == nil || x.BL == nil || a.ShipmentID != x.Shipment.ShipmentID || a.BLID != x.BL.BL.BLID || x.Shipment.Status != ShipmentArrived || a.AppliedAt < x.Shipment.ArrivedAt || x.Inspection != nil {
			return nil, tradeCorrupted()
		}
		x.InspectionPending = a
	}
	if id, ok, e := tradeIndex(KeyOriginPending, cf); e != nil {
		return nil, e
	} else if ok {
		a, e := loadOriginApplication(o, id)
		if e != nil {
			return nil, tradeSpecializedLinked(e)
		}
		if a.ContractVersion != o.Version || (a.Status != TradeApplicationDraft && a.Status != TradeApplicationPending) {
			return nil, tradeCorrupted()
		}
		if x.Origin == nil && a.BaseVersion != 0 || x.Origin != nil && (a.OriginID != x.Origin.OriginID || a.BaseVersion != x.Origin.Version) {
			return nil, tradeCorrupted()
		}
		x.OriginPending = a
	}
	if id, ok, e := tradeIndex(KeyCustomsPending, cf); e != nil {
		return nil, e
	} else if ok {
		a, e := loadCustomsApplication(o, id)
		if e != nil {
			return nil, tradeSpecializedLinked(e)
		}
		if a.ContractVersion != o.Version || (a.Status != TradeApplicationDraft && a.Status != TradeApplicationPending) || x.BL == nil {
			return nil, tradeCorrupted()
		}
		if x.Customs == nil && a.BaseVersion != 0 || x.Customs != nil && (a.DeclarationID != x.Customs.DeclarationID || a.BaseVersion != x.Customs.Version) {
			return nil, tradeCorrupted()
		}
		x.CustomsPending = a
	}
	x.Release, e = loadCustomsReleaseContext(o)
	if e != nil && e.Error() != ErrCustomsReleaseRequired {
		return nil, e
	}
	x.Delivery, e = loadTradeDeliveryContext(o, x.BL, x.Shipment, x.Release)
	if e != nil && e.Error() != ErrDeliveryNotFound {
		return nil, e
	}
	x.Settlement, e = settlementByOrder(o)
	if e != nil {
		return nil, e
	}
	if x.Settlement != nil && x.BL == nil {
		return nil, tradeCorrupted()
	}
	if e = auditOrderCompletion(x); e != nil {
		return nil, e
	}
	if len(deliveryBlockingReasons(x)) == 0 {
		if e = precheckOrderCompletion(x); e != nil {
			return nil, e
		}
	}
	return x, nil
}
func deliveryBlockingReasons(x *TradeFulfillmentContext) []string {
	r := make([]string, 0)
	if x.Delivery != nil {
		return append(r, "ALREADY_DELIVERED")
	}
	if x.Order.Status != OrderStatusConfirmed {
		r = append(r, "ORDER_NOT_CONFIRMED")
	}
	if x.Shipment == nil || x.Shipment.Status != ShipmentArrived {
		r = append(r, "SHIPMENT_NOT_ARRIVED")
	}
	if x.Inspection == nil {
		r = append(r, "INSPECTION_NOT_PASSED")
	}
	if x.OriginEffective == nil {
		r = append(r, "ORIGIN_NOT_ISSUED")
	}
	if x.CustomsEffective == nil || x.Release == nil {
		r = append(r, "CUSTOMS_NOT_RELEASED")
	}
	if x.BL == nil || x.BL.BL.Status != BLStatusSurrendered {
		r = append(r, "BL_NOT_SURRENDERED")
	}
	if x.Settlement == nil {
		r = append(r, "SETTLEMENT_REQUIRED")
	}
	if x.InspectionPending != nil || x.OriginPending != nil || x.CustomsPending != nil {
		r = append(r, "PENDING_BUSINESS_APPLICATION")
	}
	return r
}
func requireTradeDeliveryEligibility(o *TradeOrder) (*TradeDeliveryContext, error) {
	x, e := loadTradeFulfillmentContext(o)
	if e != nil {
		return nil, e
	}
	if x.Delivery != nil {
		return nil, errors.New(ErrDeliveryAlreadyExists)
	}
	if len(deliveryBlockingReasons(x)) != 0 {
		return nil, errors.New(ErrDeliveryNotEligible)
	}
	return x, nil
}
