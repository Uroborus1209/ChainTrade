package main

import "errors"

func originVersionHash(v OriginVersion) (string, error) { v.DataHash = ""; return hashJSON(v) }
func validOriginInput(i OriginInput) bool {
	return validateText(i.OriginCountry, MaxTextLength, true) == nil && validateText(i.OriginCriterion, MaxReasonLength, true) == nil && validateText(i.OriginStatement, MaxDescriptionLength, false) == nil
}
func originData(o OrderVersionSnapshot, i OriginInput) OriginBusinessData {
	return OriginBusinessData{GoodsName: o.GoodsName, GoodsDesc: o.GoodsDesc, Quantity: o.Quantity, QuantityUnit: o.QuantityUnit, OriginInput: i}
}
func loadOriginApplication(o *TradeOrder, id string) (*OriginApplication, error) {
	var a OriginApplication
	ok, e := readJSONState(KeyOriginApplication, id, &a)
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, errors.New(ErrOriginApplicationNotFound)
	}
	if a.OrderID != o.OrderID {
		return nil, errors.New(ErrPermissionDenied)
	}
	v, e := tradeContract(o, a.ContractVersion)
	if e != nil {
		return nil, e
	}
	cf := versionField(o.OrderID, a.ContractVersion)
	if a.ApplicationID != id || validateID(a.OriginID) != nil || validateID(a.InspectorID) != nil || a.ApplicantID != o.ExporterID || a.Revision < 1 || a.BaseVersion < 0 || a.CreatedAt < v.CreatedAt || a.UpdatedAt < a.CreatedAt || a.OriginBusinessData != originData(v.OrderData, a.OriginInput) || !validOriginInput(a.OriginInput) || validateReason(a.ApplyReason, false) != nil {
		return nil, tradeCorrupted()
	}
	for _, i := range [][3]string{{KeyOriginIndex, cf + ":" + id, id}, {KeyOriginContractReservation, cf, a.OriginID}, {KeyOriginReservation, a.OriginID, cf}} {
		if e = requireTradeIndexValue(i[0], i[1], i[2]); e != nil {
			return nil, e
		}
	}
	pending, has, e := tradeIndex(KeyOriginPending, cf)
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
		if a.SubmittedAt == 0 || a.ReviewedAt < a.SubmittedAt || a.ReviewedAt != a.UpdatedAt || a.ReviewerID != a.InspectorID || a.Revision < 3 || validateReason(a.ReviewReason, a.Status == TradeApplicationRejected) != nil {
			return nil, tradeCorrupted()
		}
		if e = checkTradeAuthority(o, a.Authority, a.ReviewerID, ScopeOriginCertification, a.ReviewedAt); e != nil {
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
		if a.IssuedVersion != a.BaseVersion+1 || a.IssuedVersion < 1 {
			return nil, tradeCorrupted()
		}
	} else if a.IssuedVersion != 0 {
		return nil, tradeCorrupted()
	}
	hash, e := hashJSON(a)
	if e != nil {
		return nil, e
	}
	h, e := checkTradeHistory(KeyOriginAppHistory, "ORIGIN_APPLICATION", id, o.OrderID, a.ContractVersion, a.Revision, a.Status, hash, a.UpdatedAt)
	if e != nil {
		return nil, e
	}
	prev, e := checkTradeHistoryPredecessor(KeyOriginAppHistory, h)
	if e != nil {
		return nil, e
	}
	if h.OldVersion != 0 || h.NewVersion != a.IssuedVersion || h.RelatedID != a.OriginID {
		return nil, tradeCorrupted()
	}
	if prev != nil && (prev.RelatedID != a.OriginID || prev.OperatorID != a.ApplicantID || prev.OperatorRole != RoleExporter) {
		return nil, tradeCorrupted()
	}
	switch a.Status {
	case TradeApplicationDraft:
		if (a.Revision == 1 && (h.Action != "CreateOriginApplication" || h.Reason != a.ApplyReason || a.CreatedAt != a.UpdatedAt)) || (a.Revision > 1 && (h.Action != "UpdateOriginApplicationDraft" || h.OldStatus != TradeApplicationDraft || h.Reason != "")) {
			return nil, tradeCorrupted()
		}
		if (h.Action != "CreateOriginApplication" && h.Action != "UpdateOriginApplicationDraft") || h.OperatorID != a.ApplicantID || h.OperatorRole != RoleExporter {
			return nil, tradeCorrupted()
		}
	case TradeApplicationPending:
		if h.OldStatus != TradeApplicationDraft || h.Reason != "" || h.Action != "SubmitOriginApplication" || h.OperatorID != a.ApplicantID || h.OperatorRole != RoleExporter {
			return nil, tradeCorrupted()
		}
	case TradeApplicationWithdrawn:
		if (h.OldStatus != TradeApplicationDraft && h.OldStatus != TradeApplicationPending) || h.Action != "WithdrawOriginApplication" || h.OperatorID != a.ApplicantID || h.OperatorRole != RoleExporter || h.Reason != a.WithdrawReason {
			return nil, tradeCorrupted()
		}
	case TradeApplicationApproved, TradeApplicationRejected:
		m := "ApproveOriginApplication"
		if a.Status == TradeApplicationRejected {
			m = "RejectOriginApplication"
		}
		if h.OldStatus != TradeApplicationPending || h.Action != m || h.OperatorID != a.InspectorID || h.OperatorRole != RoleInspector || h.Reason != a.ReviewReason {
			return nil, tradeCorrupted()
		}
	}
	if e = auditTradeApplication(o, tradeApplicationAudit{key: KeyOriginAppHistory, kind: "ORIGIN_APPLICATION", prefix: "Origin", id: id, logical: a.OriginID, applicant: a.ApplicantID, applicantRole: RoleExporter, reviewer: a.InspectorID, reviewerRole: RoleInspector, cv: a.ContractVersion, revision: a.Revision, base: a.BaseVersion, approved: a.IssuedVersion, created: a.CreatedAt, submitted: a.SubmittedAt, applyReason: a.ApplyReason}); e != nil {
		return nil, e
	}
	return &a, nil
}
func loadOriginMaster(o *TradeOrder, cv int64) (*OriginCertificate, error) {
	cf := versionField(o.OrderID, cv)
	id, ok, e := tradeIndex(KeyOriginUniqueContract, cf)
	if e != nil {
		return nil, e
	}
	if !ok {
		if rid, has, e := tradeIndex(KeyOriginContractReservation, cf); e != nil {
			return nil, e
		} else if has {
			if e = requireTradeIndexValue(KeyOriginReservation, rid, cf); e != nil {
				return nil, e
			}
			if e = blAbsent(KeyOrigin, rid, ErrStateCorrupted); e != nil {
				return nil, e
			}
		}
		return nil, errors.New(ErrOriginNotFound)
	}
	var c OriginCertificate
	ok, e = readJSONState(KeyOrigin, id, &c)
	if e != nil {
		return nil, e
	}
	if !ok || c.OriginID != id || c.OrderID != o.OrderID || c.ContractVersion != cv || c.ExporterID != o.ExporterID || c.ImporterID != o.ImporterID || validateID(c.DocumentID) != nil || c.Status != OriginIssued || c.Version < 1 || c.Revision != c.Version || c.IssuedAt <= 0 || c.UpdatedAt < c.IssuedAt {
		return nil, tradeCorrupted()
	}
	for _, x := range [][3]string{{KeyOriginReservation, id, cf}, {KeyOriginContractReservation, cf, id}, {KeyOriginDocumentUnique, c.DocumentID, id}} {
		if e = requireTradeIndexValue(x[0], x[1], x[2]); e != nil {
			return nil, e
		}
	}
	return &c, nil
}
func loadOriginVersion(o *TradeOrder, c *OriginCertificate, n int64) (*OriginVersion, error) {
	if n < 1 || n > c.Version {
		return nil, tradeCorrupted()
	}
	var v OriginVersion
	ok, e := readJSONState(KeyOriginVersion, versionField(c.OriginID, n), &v)
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, tradeCorrupted()
	}
	f := v.DocumentFile
	hash, e := originVersionHash(v)
	if e != nil {
		return nil, e
	}
	if v.OriginID != c.OriginID || v.OrderID != o.OrderID || v.ContractVersion != c.ContractVersion || v.Version != n || v.DocumentVersion != n || v.DocumentID != c.DocumentID || v.ExporterID != o.ExporterID || v.ImporterID != o.ImporterID || v.CreatedAt < c.IssuedAt || v.CreatedAt > c.UpdatedAt || normalizeTradePDF(&f, "certificates_of_origin") != nil || f != v.DocumentFile || hash != v.DataHash || v.TxID == "" {
		return nil, tradeCorrupted()
	}
	a, e := loadOriginApplication(o, v.ApplicationID)
	if e != nil {
		return nil, tradeSpecializedLinked(e)
	}
	if a.OriginID != c.OriginID || a.ContractVersion != c.ContractVersion || a.Status != TradeApplicationApproved || a.IssuedVersion != n || a.OriginBusinessData != v.OriginBusinessData || a.ReviewerID != v.IssuerID || a.Authority != v.Authority || a.ReviewedAt != v.CreatedAt {
		return nil, tradeCorrupted()
	}
	h, e := checkTradeHistory(KeyOriginHistory, "ORIGIN", c.OriginID, o.OrderID, c.ContractVersion, n, OriginIssued, v.DataHash, v.CreatedAt)
	if e != nil {
		return nil, e
	}
	if h.Action != "ApproveOriginApplication" || h.OperatorID != v.IssuerID || h.OperatorRole != RoleInspector || h.RelatedID != a.ApplicationID || h.Reason != a.ReviewReason || h.TxID != v.TxID || h.OldVersion != n-1 || h.NewVersion != n {
		return nil, tradeCorrupted()
	}
	prev, e := checkTradeHistoryPredecessor(KeyOriginHistory, h)
	if e != nil {
		return nil, e
	}
	if n > 1 && (prev == nil || prev.Action != "ApproveOriginApplication" || prev.NewStatus != OriginIssued || prev.NewVersion != n-1) {
		return nil, tradeCorrupted()
	}
	var ah TradeEntityHistory
	ok, e = readJSONState(KeyOriginAppHistory, versionField(a.ApplicationID, a.Revision), &ah)
	if e != nil {
		return nil, e
	}
	if !ok || ah.RequestID != h.RequestID || ah.TxID != h.TxID {
		return nil, tradeCorrupted()
	}
	return &v, nil
}
func loadOrderOriginContext(o *TradeOrder, cv int64) (*OriginCertificate, *OriginVersion, error) {
	if _, e := tradeContract(o, cv); e != nil {
		return nil, nil, e
	}
	c, e := loadOriginMaster(o, cv)
	if e != nil {
		return nil, nil, e
	}
	d, e := loadDocument(c.DocumentID)
	if e != nil {
		return nil, nil, tradeSpecializedLinked(e)
	}
	_, v, e := checkOriginDocument(o, c, d)
	if e != nil {
		return nil, nil, e
	}
	return c, v, nil
}
