package main

import (
	"errors"
	"strings"
)

func customsVersionHash(v CustomsVersion) (string, error) { v.DataHash = ""; return hashJSON(v) }
func validCustomsInput(i CustomsInput) bool {
	return validateText(i.OriginCountry, MaxTextLength, true) == nil && len(i.HSCode) >= 6 && len(i.HSCode) <= 10 && strings.Trim(i.HSCode, "0123456789") == "" && validateText(i.DeclarationPlace, MaxTextLength, true) == nil && validateText(i.DeclarationRemarks, MaxDescriptionLength, false) == nil
}
func customsData(o OrderVersionSnapshot, v *BLVersion, i CustomsInput) CustomsBusinessData {
	return CustomsBusinessData{GoodsName: o.GoodsName, GoodsDesc: o.GoodsDesc, Quantity: o.Quantity, QuantityUnit: o.QuantityUnit, Amount: o.Amount, Currency: o.Currency, PortOfLoading: v.PortOfLoading, PortOfDischarge: v.PortOfDischarge, BLRef: tradeBLRef(v), CustomsInput: i}
}
func customsBasis(o *TradeOrder, n int64) (*BLContext, *BLVersion, error) {
	c, e := loadOrderBLContext(o)
	if e != nil {
		return nil, nil, e
	}
	if n < 1 || n > c.BL.Version {
		return nil, nil, errors.New(ErrVersionConflict)
	}
	v, e := loadBLVersion(c.BL, n)
	return c, v, e
}
func currentCustomsBasis(o *TradeOrder, n int64) (*BLContext, *BLVersion, error) {
	c, v, e := customsBasis(o, n)
	if e != nil {
		return nil, nil, e
	}
	if c.BL.Version != n {
		return nil, nil, errors.New(ErrCustomsBLVersionMismatch)
	}
	if c.BL.ConfirmationStatus != BLConfirmationAccepted || c.BL.PendingAmendmentID != "" {
		return nil, nil, errors.New(ErrBLNotAccepted)
	}
	return c, v, nil
}

// 查询海关历史记录关联的提单版本
func customsHistoricalBLVersion(o *TradeOrder, ref TradeVersionRef) (*BLVersion, error) {
	if e := requireTradeIndexValue(KeyOrderBLUnique, o.OrderID, ref.ID); e != nil {
		return nil, e
	}
	b, e := loadBL(ref.ID)
	if e != nil {
		return nil, blLinkedError(e)
	}
	if !validBLFormalMaster(b, o) || b.BLID != ref.ID {
		return nil, tradeCorrupted()
	}
	basis, e := loadLCVersion(b.LCID, b.LCVersion)
	if e != nil {
		return nil, blLinkedError(e)
	}
	if basis.DataHash != b.LCBasisHash || basis.OrderID != o.OrderID || basis.ContractVersion != b.ContractVersion {
		return nil, tradeCorrupted()
	}
	d, e := loadDocument(b.DocumentID)
	if e != nil {
		return nil, blLinkedError(e)
	}
	if d.DocumentType != DocumentTypeBillOfLading || d.OrderID != o.OrderID || d.ContractVersion != b.ContractVersion || d.DocumentID != b.DocumentID || d.EffectiveVersion != b.Version {
		return nil, tradeCorrupted()
	}
	for _, k := range [][3]string{{KeyBLDocumentUnique, d.DocumentID, b.BLID}, {KeyOrderDocumentIndex, o.OrderID + ":" + d.DocumentID, d.DocumentID}, {KeyContractDocumentIndex, versionField(o.OrderID, b.ContractVersion) + ":" + d.DocumentID, d.DocumentID}} {
		if e = requireTradeIndexValue(k[0], k[1], k[2]); e != nil {
			return nil, e
		}
	}
	v, _, e := checkBLDocumentVersion(o, b, d, basis, ref.Version)
	if e != nil {
		return nil, blLinkedError(e)
	}
	if tradeBLRef(v) != ref {
		return nil, tradeCorrupted()
	}
	return v, nil
}
func loadCustomsApplication(o *TradeOrder, id string) (*CustomsApplication, error) {
	return loadCustomsApplicationMode(o, id, false)
}
func loadCustomsApplicationMode(o *TradeOrder, id string, historical bool) (*CustomsApplication, error) {
	var a CustomsApplication
	ok, e := readJSONState(KeyCustomsApplication, id, &a)
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, errors.New(ErrCustomsApplicationNotFound)
	}
	if a.OrderID != o.OrderID {
		return nil, errors.New(ErrPermissionDenied)
	}
	v, e := tradeContract(o, a.ContractVersion)
	if e != nil {
		return nil, e
	}
	var bv *BLVersion
	if historical {
		bv, e = customsHistoricalBLVersion(o, a.BLRef)
	} else {
		_, bv, e = customsBasis(o, a.BLRef.Version)
	}
	if e != nil {
		return nil, tradeSpecializedLinked(e)
	}
	f := a.DocumentFile
	if normalizeCustomsFile(&f) != nil || f != a.DocumentFile {
		return nil, tradeCorrupted()
	}
	cf := versionField(o.OrderID, a.ContractVersion)
	if a.ApplicationID != id || validateID(a.DeclarationID) != nil || validateID(a.CustomsID) != nil || a.ApplicantID != o.ImporterID || a.Revision < 1 || a.BaseVersion < 0 || a.CreatedAt < v.CreatedAt || a.UpdatedAt < bv.CreatedAt || a.ContractVersion != bv.ContractVersion || a.UpdatedAt < a.CreatedAt || a.CustomsBusinessData != customsData(v.OrderData, bv, a.CustomsInput) || !validCustomsInput(a.CustomsInput) || validateReason(a.ApplyReason, false) != nil {
		return nil, tradeCorrupted()
	}
	for _, i := range [][3]string{{KeyCustomsIndex, cf + ":" + id, id}, {KeyCustomsContractReservation, cf, a.DeclarationID}, {KeyCustomsReservation, a.DeclarationID, cf}} {
		if e = requireTradeIndexValue(i[0], i[1], i[2]); e != nil {
			return nil, e
		}
	}
	pending, has, e := tradeIndex(KeyCustomsPending, cf)
	if e != nil {
		return nil, e
	}
	if a.Status == TradeApplicationDraft || a.Status == TradeApplicationPending {
		if !has || pending != id {
			return nil, tradeCorrupted()
		}
	} else if pending == id {
		return nil, tradeCorrupted()
	}
	if a.SubmittedAt != 0 && (a.SubmittedAt < a.CreatedAt || a.SubmittedAt > a.UpdatedAt) {
		return nil, tradeCorrupted()
	}
	switch a.Status {
	case TradeApplicationDraft:
		if a.SubmittedAt != 0 {
			return nil, tradeCorrupted()
		}
	case TradeApplicationPending:
		if a.SubmittedAt == 0 || a.UpdatedAt != a.SubmittedAt || a.Revision < 2 {
			return nil, tradeCorrupted()
		}
	case TradeApplicationApproved, TradeApplicationRejected:
		if a.SubmittedAt == 0 || a.ReviewedAt < a.SubmittedAt || a.ReviewedAt != a.UpdatedAt || a.ReviewerID != a.CustomsID || a.Revision < 3 || validateReason(a.ReviewReason, a.Status == TradeApplicationRejected) != nil {
			return nil, tradeCorrupted()
		}
		if e = checkTradeAuthority(o, a.Authority, a.ReviewerID, ScopeCustomsReview, a.ReviewedAt); e != nil {
			return nil, e
		}
	case TradeApplicationWithdrawn:
		if a.Revision < 2 || a.WithdrawnAt != a.UpdatedAt || validateReason(a.WithdrawReason, true) != nil {
			return nil, tradeCorrupted()
		}
	default:
		return nil, tradeCorrupted()
	}
	if a.Status != TradeApplicationApproved && a.Status != TradeApplicationRejected && (a.ReviewerID != "" || a.ReviewReason != "" || a.ReviewedAt != 0 || a.Authority != (RegulatoryAuthorityRef{})) {
		return nil, tradeCorrupted()
	}
	if a.Status != TradeApplicationWithdrawn && (a.WithdrawnAt != 0 || a.WithdrawReason != "") {
		return nil, tradeCorrupted()
	}
	if a.Status == TradeApplicationApproved {
		if a.ApprovedVersion != a.BaseVersion+1 || a.ApprovedVersion < 1 {
			return nil, tradeCorrupted()
		}
	} else if a.ApprovedVersion != 0 {
		return nil, tradeCorrupted()
	}
	hash, e := hashJSON(a)
	if e != nil {
		return nil, e
	}
	h, e := checkTradeHistory(KeyCustomsAppHistory, "CUSTOMS_APPLICATION", id, o.OrderID, a.ContractVersion, a.Revision, a.Status, hash, a.UpdatedAt)
	if e != nil {
		return nil, e
	}
	prev, e := checkTradeHistoryPredecessor(KeyCustomsAppHistory, h)
	if e != nil {
		return nil, e
	}
	if h.OldVersion != 0 || h.NewVersion != a.ApprovedVersion || h.RelatedID != a.DeclarationID {
		return nil, tradeCorrupted()
	}
	if prev != nil && (prev.RelatedID != a.DeclarationID || prev.OperatorID != a.ApplicantID || prev.OperatorRole != RoleImporter) {
		return nil, tradeCorrupted()
	}
	switch a.Status {
	case TradeApplicationDraft:
		if (a.Revision == 1 && (h.Action != "CreateCustomsApplication" || h.Reason != a.ApplyReason || a.CreatedAt != a.UpdatedAt)) || (a.Revision > 1 && (h.Action != "UpdateCustomsApplicationDraft" || h.OldStatus != TradeApplicationDraft || h.Reason != "")) {
			return nil, tradeCorrupted()
		}
		if (h.Action != "CreateCustomsApplication" && h.Action != "UpdateCustomsApplicationDraft") || h.OperatorID != a.ApplicantID || h.OperatorRole != RoleImporter {
			return nil, tradeCorrupted()
		}
	case TradeApplicationPending:
		if h.OldStatus != TradeApplicationDraft || h.Reason != "" || h.Action != "SubmitCustomsApplication" || h.OperatorID != a.ApplicantID || h.OperatorRole != RoleImporter {
			return nil, tradeCorrupted()
		}
	case TradeApplicationWithdrawn:
		if (h.OldStatus != TradeApplicationDraft && h.OldStatus != TradeApplicationPending) || h.Action != "WithdrawCustomsApplication" || h.OperatorID != a.ApplicantID || h.OperatorRole != RoleImporter || h.Reason != a.WithdrawReason {
			return nil, tradeCorrupted()
		}
	case TradeApplicationApproved, TradeApplicationRejected:
		m := "ApproveCustomsApplication"
		if a.Status == TradeApplicationRejected {
			m = "RejectCustomsApplication"
		}
		if h.OldStatus != TradeApplicationPending || h.Action != m || h.OperatorID != a.CustomsID || h.OperatorRole != RoleCustoms || h.Reason != a.ReviewReason {
			return nil, tradeCorrupted()
		}
	}
	if e = auditTradeApplication(o, tradeApplicationAudit{key: KeyCustomsAppHistory, kind: "CUSTOMS_APPLICATION", prefix: "Customs", id: id, logical: a.DeclarationID, applicant: a.ApplicantID, applicantRole: RoleImporter, reviewer: a.CustomsID, reviewerRole: RoleCustoms, cv: a.ContractVersion, revision: a.Revision, base: a.BaseVersion, approved: a.ApprovedVersion, created: a.CreatedAt, submitted: a.SubmittedAt, applyReason: a.ApplyReason}); e != nil {
		return nil, e
	}
	return &a, nil
}
func loadCustomsMaster(o *TradeOrder, cv int64) (*CustomsDeclaration, error) {
	cf := versionField(o.OrderID, cv)
	id, ok, e := tradeIndex(KeyCustomsUniqueContract, cf)
	if e != nil {
		return nil, e
	}
	if !ok {
		if rid, has, e := tradeIndex(KeyCustomsContractReservation, cf); e != nil {
			return nil, e
		} else if has {
			if e = requireTradeIndexValue(KeyCustomsReservation, rid, cf); e != nil {
				return nil, e
			}
			if e = blAbsent(KeyCustoms, rid, ErrStateCorrupted); e != nil {
				return nil, e
			}
		}
		return nil, errors.New(ErrCustomsNotFound)
	}
	var c CustomsDeclaration
	ok, e = readJSONState(KeyCustoms, id, &c)
	if e != nil {
		return nil, e
	}
	if !ok || c.DeclarationID != id || c.OrderID != o.OrderID || c.ContractVersion != cv || c.ImporterID != o.ImporterID || validateID(c.DocumentID) != nil || (c.Status != CustomsApproved && c.Status != CustomsReleased) || c.Version < 1 || (c.Status == CustomsApproved && (c.Revision != c.Version || c.ReleaseID != "" || c.ReleasedAt != 0 || c.UpdatedAt != c.ApprovedAt)) || (c.Status == CustomsReleased && (c.Revision != c.Version+1 || validateID(c.ReleaseID) != nil || c.ReleasedAt != c.UpdatedAt || c.ReleasedAt < c.ApprovedAt)) || c.ApprovedAt <= 0 || c.UpdatedAt < c.ApprovedAt {
		return nil, tradeCorrupted()
	}
	for _, x := range [][3]string{{KeyCustomsReservation, id, cf}, {KeyCustomsContractReservation, cf, id}, {KeyCustomsDocumentUnique, c.DocumentID, id}} {
		if e = requireTradeIndexValue(x[0], x[1], x[2]); e != nil {
			return nil, e
		}
	}
	return &c, nil
}
func loadCustomsVersionMode(o *TradeOrder, c *CustomsDeclaration, n int64, historical bool) (*CustomsVersion, error) {
	if n < 1 || n > c.Version {
		return nil, tradeCorrupted()
	}
	var v CustomsVersion
	ok, e := readJSONState(KeyCustomsVersion, versionField(c.DeclarationID, n), &v)
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, tradeCorrupted()
	}
	f := v.DocumentFile
	hash, e := customsVersionHash(v)
	if e != nil {
		return nil, e
	}
	if v.DeclarationID != c.DeclarationID || v.OrderID != o.OrderID || v.ContractVersion != c.ContractVersion || v.Version != n || v.DocumentVersion != n || v.DocumentID != c.DocumentID || v.ImporterID != o.ImporterID || v.CreatedAt <= 0 || v.CreatedAt > c.ApprovedAt || normalizeTradePDF(&f, "customs_declarations") != nil || f != v.DocumentFile || hash != v.DataHash || v.TxID == "" {
		return nil, tradeCorrupted()
	}
	a, e := loadCustomsApplicationMode(o, v.ApplicationID, historical)
	if e != nil {
		return nil, tradeSpecializedLinked(e)
	}
	if a.DeclarationID != c.DeclarationID || a.ContractVersion != c.ContractVersion || a.Status != TradeApplicationApproved || a.ApprovedVersion != n || a.CustomsBusinessData != v.CustomsBusinessData || a.DocumentFile != v.DocumentFile || a.ReviewerID != v.ReviewerID || a.Authority != v.Authority || a.ReviewedAt != v.CreatedAt {
		return nil, tradeCorrupted()
	}
	h, e := checkTradeHistory(KeyCustomsHistory, "CUSTOMS", c.DeclarationID, o.OrderID, c.ContractVersion, n, CustomsApproved, v.DataHash, v.CreatedAt)
	if e != nil {
		return nil, e
	}
	if h.Action != "ApproveCustomsApplication" || h.OperatorID != v.ReviewerID || h.OperatorRole != RoleCustoms || h.RelatedID != a.ApplicationID || h.Reason != a.ReviewReason || h.TxID != v.TxID || h.OldVersion != n-1 || h.NewVersion != n {
		return nil, tradeCorrupted()
	}
	prev, e := checkTradeHistoryPredecessor(KeyCustomsHistory, h)
	if e != nil {
		return nil, e
	}
	if n > 1 && (prev == nil || prev.Action != "ApproveCustomsApplication" || prev.NewStatus != CustomsApproved || prev.NewVersion != n-1) {
		return nil, tradeCorrupted()
	}
	var ah TradeEntityHistory
	ok, e = readJSONState(KeyCustomsAppHistory, versionField(a.ApplicationID, a.Revision), &ah)
	if e != nil {
		return nil, e
	}
	if !ok || ah.RequestID != h.RequestID || ah.TxID != h.TxID {
		return nil, tradeCorrupted()
	}
	return &v, nil
}
func loadOrderCustomsContext(o *TradeOrder, cv int64) (*CustomsDeclaration, *CustomsVersion, error) {
	if _, e := tradeContract(o, cv); e != nil {
		return nil, nil, e
	}
	c, e := loadCustomsMaster(o, cv)
	if e != nil {
		return nil, nil, e
	}
	d, e := loadDocument(c.DocumentID)
	if e != nil {
		return nil, nil, tradeSpecializedLinked(e)
	}
	_, v, e := checkCustomsDocument(o, c, d)
	if e != nil {
		return nil, nil, e
	}
	if e = checkCustomsReleaseState(o, c); e != nil {
		return nil, nil, e
	}
	return c, v, nil
}

// 校验海关放行记录与主记录的一致性
func checkCustomsReleaseState(o *TradeOrder, c *CustomsDeclaration) error {
	if o == nil || c == nil || c.ContractVersion != o.Version {
		return tradeCorrupted()
	}
	_, e := readCustomsRelease(o)
	if e == nil {
		if c.Status != CustomsReleased {
			return tradeCorrupted()
		}
		return nil
	}
	if e.Error() == ErrCustomsReleaseRequired {
		if c.Status != CustomsApproved {
			return tradeCorrupted()
		}
		return nil
	}
	return e
}
