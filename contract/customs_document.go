package main

import "errors"

func normalizeCustomsFile(f *DocumentFile) error {
	return normalizeTradePDF(f, "customs_declarations")
}
func validCustomsDocumentHistory(h *DocumentHistory) bool {
	if h == nil || h.Action != "ApproveCustomsApplication" || h.OperatorRole != RoleCustoms || validateID(h.OperatorID) != nil || validateID(h.RequestID) != nil || h.TxID == "" || h.Timestamp <= 0 || h.Revision < 1 || h.DocumentVersion != h.Revision || h.NewStatus != DocumentStatusApproved || validateReason(h.Reason, false) != nil {
		return false
	}
	f := h.NewFile
	if normalizeCustomsFile(&f) != nil || f != h.NewFile {
		return false
	}
	if h.Revision == 1 {
		return h.OldFile == nil && h.OldStatus == ""
	}
	if h.OldFile == nil || h.OldStatus != DocumentStatusApproved {
		return false
	}
	old := *h.OldFile
	return normalizeCustomsFile(&old) == nil && old == *h.OldFile && old.FileHash != f.FileHash
}
func checkCustomsDocumentVersion(o *TradeOrder, c *CustomsDeclaration, d *TradeDocument, n int64) (*CustomsVersion, *DocumentVersion, error) {
	return checkCustomsDocumentVersionMode(o, c, d, n, false)
}
func checkCustomsDocumentVersionMode(o *TradeOrder, c *CustomsDeclaration, d *TradeDocument, n int64, historical bool) (*CustomsVersion, *DocumentVersion, error) {
	v, e := loadCustomsVersionMode(o, c, n, historical)
	if e != nil {
		return nil, nil, e
	}
	f, e := checkedDocumentVersion(d, n)
	if e != nil {
		return nil, nil, e
	}
	a, e := loadCustomsApplicationMode(o, v.ApplicationID, historical)
	if e != nil {
		return nil, nil, e
	}
	if (n == 1 && d.CreatedAt != a.CreatedAt) || f.DocumentFile != v.DocumentFile || f.Status != DocumentStatusApproved || f.CreatorID != a.ApplicantID || f.SubmitterID != a.ApplicantID || f.CreatedAt != a.CreatedAt || f.SubmittedAt != a.SubmittedAt || f.ReviewerID != v.ReviewerID || f.ReviewedAt != v.CreatedAt || f.UpdatedAt != v.CreatedAt || f.ReviewReason != a.ReviewReason {
		return nil, nil, tradeCorrupted()
	}
	var h DocumentHistory
	ok, e := readJSONState(KeyDocumentHistory, versionField(d.DocumentID, n), &h)
	if e != nil {
		return nil, nil, e
	}
	if !ok || !validCustomsDocumentHistory(&h) || h.DocumentID != d.DocumentID || h.Revision != n || h.NewFile != v.DocumentFile || h.OperatorID != v.ReviewerID || h.Timestamp != v.CreatedAt || h.TxID != v.TxID || h.Reason != a.ReviewReason {
		return nil, nil, tradeCorrupted()
	}
	var ah TradeEntityHistory
	ok, e = readJSONState(KeyCustomsAppHistory, versionField(a.ApplicationID, a.Revision), &ah)
	if e != nil {
		return nil, nil, e
	}
	if !ok || ah.RequestID != h.RequestID || ah.TxID != h.TxID {
		return nil, nil, tradeCorrupted()
	}
	if n > 1 {
		prev, e := loadCustomsVersionMode(o, c, n-1, historical)
		if e != nil {
			return nil, nil, e
		}
		if h.OldFile == nil || *h.OldFile != prev.DocumentFile {
			return nil, nil, tradeCorrupted()
		}
	}
	return v, f, nil
}
func checkCustomsDocument(o *TradeOrder, c *CustomsDeclaration, d *TradeDocument) (*DocumentDetailResult, *CustomsVersion, error) {
	if d.DocumentType != DocumentTypeCustomsDeclaration || d.DocumentID != c.DocumentID || d.OrderID != o.OrderID || d.ContractVersion != c.ContractVersion || d.CreatorID != o.ImporterID || d.LatestVersion != c.Version || d.EffectiveVersion != c.Version || d.Revision != c.Version || d.PendingVersion != 0 || d.UpdatedAt != c.ApprovedAt {
		return nil, nil, tradeCorrupted()
	}
	for _, x := range [][3]string{{KeyOrderDocumentIndex, o.OrderID + ":" + d.DocumentID, d.DocumentID}, {KeyContractDocumentIndex, versionField(o.OrderID, c.ContractVersion) + ":" + d.DocumentID, d.DocumentID}} {
		if e := blRequireIndex(x[0], x[1], x[2]); e != nil {
			return nil, nil, e
		}
	}
	first, firstFile, e := checkCustomsDocumentVersion(o, c, d, 1)
	if e != nil {
		return nil, nil, e
	}
	if first.CreatedAt > c.ApprovedAt || d.CreatedAt > first.CreatedAt {
		return nil, nil, tradeCorrupted()
	}
	v, f := first, firstFile
	for n := int64(2); n <= c.Version; n++ {
		next, file, err := checkCustomsDocumentVersion(o, c, d, n)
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
	if e = auditTradeNextSlots(c.DeclarationID, c.Version, KeyCustomsVersion); e != nil {
		return nil, nil, e
	}
	if e = auditTradeNextSlots(c.DeclarationID, c.Revision, KeyCustomsHistory); e != nil {
		return nil, nil, e
	}
	if v.CreatedAt != c.ApprovedAt {
		return nil, nil, tradeCorrupted()
	}
	return &DocumentDetailResult{Document: d, Latest: f, Effective: f, IsCurrentContract: c.ContractVersion == o.Version}, v, nil
}
func customsDocumentDetail(o *TradeOrder, d *TradeDocument) (*DocumentDetailResult, error) {
	c, e := loadCustomsMaster(o, d.ContractVersion)
	if e != nil {
		return nil, tradeSpecializedLinked(e)
	}
	r, _, e := checkCustomsDocument(o, c, d)
	if e != nil {
		return nil, e
	}
	if e = checkCustomsReleaseState(o, c); e != nil {
		return nil, e
	}
	if c.Status == CustomsReleased {
		if _, e = loadCustomsReleaseContext(o); e != nil {
			return nil, e
		}
	}
	return r, nil
}
func writeCustomsDocument(c *CustomsDeclaration, a *CustomsApplication, old, v *CustomsVersion, ctx *IdempotencyContext, tx *TransactionInfo) error {
	n := v.Version
	id := c.DocumentID
	var d *TradeDocument
	var e error
	if n == 1 {
		if e = blAbsent(KeyDocument, id, ErrDocumentExists); e != nil {
			return e
		}
		d = &TradeDocument{DocumentID: id, DocumentType: DocumentTypeCustomsDeclaration, OrderID: c.OrderID, ContractVersion: c.ContractVersion, CreatorID: a.ApplicantID, CreatedAt: a.CreatedAt}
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
	f := DocumentVersion{DocumentID: id, Version: n, DocumentFile: v.DocumentFile, Status: DocumentStatusApproved, CreatorID: a.ApplicantID, CreatedAt: a.CreatedAt, SubmitterID: a.ApplicantID, SubmittedAt: a.SubmittedAt, ReviewerID: a.CustomsID, ReviewReason: a.ReviewReason, ReviewedAt: tx.Timestamp, UpdatedAt: tx.Timestamp}
	h := DocumentHistory{DocumentID: id, DocumentVersion: n, Revision: n, Action: ctx.Method, OperatorID: a.CustomsID, OperatorRole: RoleCustoms, NewStatus: DocumentStatusApproved, NewFile: v.DocumentFile, Reason: a.ReviewReason, RequestID: ctx.RequestID, TxID: tx.TxID, Timestamp: tx.Timestamp}
	if old != nil {
		h.OldStatus = DocumentStatusApproved
		of := old.DocumentFile
		h.OldFile = &of
	}
	if !validCustomsDocumentHistory(&h) {
		return errors.New(ErrInternal)
	}
	if n == 1 {
		for _, x := range []struct {
			k, f string
			v    interface{}
		}{{KeyDocument, id, d}, {KeyOrderDocumentIndex, c.OrderID + ":" + id, id}, {KeyContractDocumentIndex, versionField(c.OrderID, c.ContractVersion) + ":" + id, id}, {KeyCustomsDocumentUnique, id, c.DeclarationID}} {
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
