package main

import "errors"

func normalizeOriginFile(f *DocumentFile) error {
	return normalizeTradePDF(f, "certificates_of_origin")
}
func validOriginDocumentHistory(h *DocumentHistory) bool {
	if h == nil || h.Action != "ApproveOriginApplication" || h.OperatorRole != RoleInspector || validateID(h.OperatorID) != nil || validateID(h.RequestID) != nil || h.TxID == "" || h.Timestamp <= 0 || h.Revision < 1 || h.DocumentVersion != h.Revision || h.NewStatus != DocumentStatusApproved || validateReason(h.Reason, false) != nil {
		return false
	}
	f := h.NewFile
	if normalizeOriginFile(&f) != nil || f != h.NewFile {
		return false
	}
	if h.Revision == 1 {
		return h.OldFile == nil && h.OldStatus == ""
	}
	if h.OldFile == nil || h.OldStatus != DocumentStatusApproved {
		return false
	}
	old := *h.OldFile
	return normalizeOriginFile(&old) == nil && old == *h.OldFile && old.FileHash != f.FileHash
}
func checkOriginDocumentVersion(o *TradeOrder, c *OriginCertificate, d *TradeDocument, n int64) (*OriginVersion, *DocumentVersion, error) {
	v, e := loadOriginVersion(o, c, n)
	if e != nil {
		return nil, nil, e
	}
	f, e := checkedDocumentVersion(d, n)
	if e != nil {
		return nil, nil, e
	}
	a, e := loadOriginApplication(o, v.ApplicationID)
	if e != nil {
		return nil, nil, e
	}
	if (n == 1 && d.CreatedAt != a.CreatedAt) || f.DocumentFile != v.DocumentFile || f.Status != DocumentStatusApproved || f.CreatorID != a.ApplicantID || f.SubmitterID != a.ApplicantID || f.CreatedAt != a.CreatedAt || f.SubmittedAt != a.SubmittedAt || f.ReviewerID != v.IssuerID || f.ReviewedAt != v.CreatedAt || f.UpdatedAt != v.CreatedAt || f.ReviewReason != a.ReviewReason {
		return nil, nil, tradeCorrupted()
	}
	var h DocumentHistory
	ok, e := readJSONState(KeyDocumentHistory, versionField(d.DocumentID, n), &h)
	if e != nil {
		return nil, nil, e
	}
	if !ok || !validOriginDocumentHistory(&h) || h.DocumentID != d.DocumentID || h.Revision != n || h.NewFile != v.DocumentFile || h.OperatorID != v.IssuerID || h.Timestamp != v.CreatedAt || h.TxID != v.TxID || h.Reason != a.ReviewReason {
		return nil, nil, tradeCorrupted()
	}
	var ah TradeEntityHistory
	ok, e = readJSONState(KeyOriginAppHistory, versionField(a.ApplicationID, a.Revision), &ah)
	if e != nil {
		return nil, nil, e
	}
	if !ok || ah.RequestID != h.RequestID || ah.TxID != h.TxID {
		return nil, nil, tradeCorrupted()
	}
	if n > 1 {
		prev, e := loadOriginVersion(o, c, n-1)
		if e != nil {
			return nil, nil, e
		}
		if h.OldFile == nil || *h.OldFile != prev.DocumentFile {
			return nil, nil, tradeCorrupted()
		}
	}
	return v, f, nil
}
func checkOriginDocument(o *TradeOrder, c *OriginCertificate, d *TradeDocument) (*DocumentDetailResult, *OriginVersion, error) {
	if d.DocumentType != DocumentTypeCertificateOfOrigin || d.DocumentID != c.DocumentID || d.OrderID != o.OrderID || d.ContractVersion != c.ContractVersion || d.CreatorID != o.ExporterID || d.LatestVersion != c.Version || d.EffectiveVersion != c.Version || d.Revision != c.Version || d.PendingVersion != 0 || d.UpdatedAt != c.UpdatedAt {
		return nil, nil, tradeCorrupted()
	}
	for _, x := range [][3]string{{KeyOrderDocumentIndex, o.OrderID + ":" + d.DocumentID, d.DocumentID}, {KeyContractDocumentIndex, versionField(o.OrderID, c.ContractVersion) + ":" + d.DocumentID, d.DocumentID}} {
		if e := blRequireIndex(x[0], x[1], x[2]); e != nil {
			return nil, nil, e
		}
	}
	first, firstFile, e := checkOriginDocumentVersion(o, c, d, 1)
	if e != nil {
		return nil, nil, e
	}
	if first.CreatedAt != c.IssuedAt || d.CreatedAt > c.IssuedAt {
		return nil, nil, tradeCorrupted()
	}
	v, f := first, firstFile
	for n := int64(2); n <= c.Version; n++ {
		next, file, err := checkOriginDocumentVersion(o, c, d, n)
		if err != nil {
			return nil, nil, err
		}
		if next.CreatedAt < v.CreatedAt || next.DocumentFile.FileHash == v.DocumentFile.FileHash {
			return nil, nil, tradeCorrupted()
		}
		v, f = next, file
	}
	if e = auditTradeNextSlots(d.DocumentID, c.Version, KeyDocumentVersion, KeyDocumentHistory); e != nil {
		return nil, nil, e
	}
	if e = auditTradeNextSlots(c.OriginID, c.Version, KeyOriginVersion); e != nil {
		return nil, nil, e
	}
	if e = auditTradeNextSlots(c.OriginID, c.Revision, KeyOriginHistory); e != nil {
		return nil, nil, e
	}
	if v.CreatedAt != c.UpdatedAt {
		return nil, nil, tradeCorrupted()
	}
	return &DocumentDetailResult{Document: d, Latest: f, Effective: f, IsCurrentContract: c.ContractVersion == o.Version}, v, nil
}
func originDocumentDetail(o *TradeOrder, d *TradeDocument) (*DocumentDetailResult, error) {
	c, e := loadOriginMaster(o, d.ContractVersion)
	if e != nil {
		return nil, tradeSpecializedLinked(e)
	}
	r, _, e := checkOriginDocument(o, c, d)
	return r, e
}
func writeOriginDocument(c *OriginCertificate, a *OriginApplication, old, v *OriginVersion, ctx *IdempotencyContext, tx *TransactionInfo) error {
	n := v.Version
	id := c.DocumentID
	var d *TradeDocument
	var e error
	if n == 1 {
		if e = blAbsent(KeyDocument, id, ErrDocumentExists); e != nil {
			return e
		}
		d = &TradeDocument{DocumentID: id, DocumentType: DocumentTypeCertificateOfOrigin, OrderID: c.OrderID, ContractVersion: c.ContractVersion, CreatorID: a.ApplicantID, CreatedAt: a.CreatedAt}
	} else {
		d, e = loadDocument(id)
		if e != nil {
			return e
		}
	}
	d.LatestVersion = n
	d.EffectiveVersion = n
	d.Revision = n
	d.UpdatedAt = tx.Timestamp
	f := DocumentVersion{DocumentID: id, Version: n, DocumentFile: v.DocumentFile, Status: DocumentStatusApproved, CreatorID: a.ApplicantID, CreatedAt: a.CreatedAt, SubmitterID: a.ApplicantID, SubmittedAt: a.SubmittedAt, ReviewerID: a.InspectorID, ReviewReason: a.ReviewReason, ReviewedAt: tx.Timestamp, UpdatedAt: tx.Timestamp}
	h := DocumentHistory{DocumentID: id, DocumentVersion: n, Revision: n, Action: ctx.Method, OperatorID: a.InspectorID, OperatorRole: RoleInspector, NewStatus: DocumentStatusApproved, NewFile: v.DocumentFile, Reason: a.ReviewReason, RequestID: ctx.RequestID, TxID: tx.TxID, Timestamp: tx.Timestamp}
	if old != nil {
		h.OldStatus = DocumentStatusApproved
		of := old.DocumentFile
		h.OldFile = &of
	}
	if !validOriginDocumentHistory(&h) {
		return errors.New(ErrInternal)
	}
	if n == 1 {
		for _, x := range []struct {
			k, f string
			v    interface{}
		}{{KeyDocument, id, d}, {KeyOrderDocumentIndex, c.OrderID + ":" + id, id}, {KeyContractDocumentIndex, versionField(c.OrderID, c.ContractVersion) + ":" + id, id}, {KeyOriginDocumentUnique, id, c.OriginID}} {
			if e = createJSONState(x.k, x.f, x.v); e != nil {
				return e
			}
		}
	} else {
		if e = writeJSONState(KeyDocument, id, d); e != nil {
			return e
		}
	}
	if e = createJSONState(KeyDocumentVersion, versionField(id, n), &f); e != nil {
		return e
	}
	return createJSONState(KeyDocumentHistory, versionField(id, n), &h)
}
func checkedTradeDocumentVersion(o *TradeOrder, d *TradeDocument, n int64) (*DocumentVersion, error) {
	if d.DocumentType == DocumentTypeCustomsDeclaration {
		if n < 1 || n > d.LatestVersion {
			return nil, errors.New(ErrVersionNotFound)
		}
		c, e := loadCustomsMaster(o, d.ContractVersion)
		if e != nil {
			return nil, e
		}
		_, f, e := checkCustomsDocumentVersion(o, c, d, n)
		return f, e
	}
	if d.DocumentType != DocumentTypeCertificateOfOrigin {
		return checkedDocumentVersion(d, n)
	}
	if n < 1 || n > d.LatestVersion {
		return nil, errors.New(ErrVersionNotFound)
	}
	c, e := loadOriginMaster(o, d.ContractVersion)
	if e != nil {
		return nil, e
	}
	_, f, e := checkOriginDocumentVersion(o, c, d, n)
	return f, e
}
