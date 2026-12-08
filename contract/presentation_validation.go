package main

import (
	"errors"
	"math"
	"reflect"
	"sort"
	"strings"
)

func presentationErr(s string) error                  { return errors.New(s) }
func invoiceHash(i CommercialInvoice) (string, error) { i.DataHash = ""; return hashJSON(i) }
func presentationSnapshotHash(s LCPresentationSnapshot) (string, error) {
	s.DataHash = ""
	return hashJSON(s)
}
func buildCommercialInvoice(o *TradeOrder, input *CommercialInvoiceInput, now int64) (*CommercialInvoice, error) {
	if input == nil {
		return nil, nil
	}
	f := input.DocumentFile
	if validateText(input.InvoiceNo, MaxTextLength, true) != nil || input.IssueDate <= 0 || input.IssueDate > now || normalizeTradePDF(&f, "commercial_invoices") != nil {
		return nil, presentationErr(ErrInvalidCommercialInvoice)
	}
	i := &CommercialInvoice{InvoiceNo: input.InvoiceNo, IssueDate: input.IssueDate, OrderID: o.OrderID, ContractVersion: o.Version, ExporterID: o.ExporterID, ImporterID: o.ImporterID, GoodsName: o.GoodsName, Quantity: o.Quantity, QuantityUnit: o.QuantityUnit, Amount: o.Amount, Currency: o.Currency, DocumentFile: f}
	var e error
	i.DataHash, e = invoiceHash(*i)
	return i, e
}
func validatePresentationTime(lc *LCVersion, bl *BLVersion, at int64) (int64, error) {
	if lc == nil || bl == nil || bl.OnBoardDate <= 0 || at < bl.OnBoardDate || lc.ExpiryAt <= 0 || lc.LatestShipmentAt <= 0 || lc.PresentationDays <= 0 || lc.PresentationDays > math.MaxInt64/86400 {
		return 0, presentationErr(ErrInvalidPresentationTime)
	}
	span := lc.PresentationDays * 86400
	if bl.OnBoardDate > math.MaxInt64-span {
		return 0, presentationErr(ErrInvalidPresentationTime)
	}
	deadline := bl.OnBoardDate + span
	if bl.OnBoardDate > lc.LatestShipmentAt {
		return 0, presentationErr(ErrLCShipmentDeadlineExceeded)
	}
	if at >= lc.ExpiryAt {
		return 0, presentationErr(ErrLCExpired)
	}
	if at > deadline {
		return 0, presentationErr(ErrLCPresentationDeadlineExceeded)
	}
	return deadline, nil
}
func presentationDocType(t string) bool {
	switch t {
	case DocumentTypeTradeContract, DocumentTypeBillOfLading, DocumentTypeCertificateOfOrigin, DocumentTypeCustomsDeclaration:
		return true
	}
	return false
}

// 解析交单所引用的单证版本
func resolvePresentationDocument(o *TradeOrder, b *BLContext, in PresentationDocumentInput, current bool) (PresentationDocumentRef, error) {
	r := PresentationDocumentRef{DocumentType: in.DocumentType, DocumentID: in.DocumentID, DocumentVersion: in.DocumentVersion, ContractVersion: o.Version}
	if !presentationDocType(in.DocumentType) || validateID(in.DocumentID) != nil || in.DocumentVersion < 1 {
		return r, presentationErr(ErrInvalidArgument)
	}
	d, e := loadDocument(in.DocumentID)
	if e != nil {
		return r, e
	}
	if d.OrderID != o.OrderID || d.ContractVersion != o.Version || d.DocumentType != in.DocumentType {
		return r, presentationErr(ErrPermissionDenied)
	}
	detail, e := documentDetail(o, d.DocumentID)
	if e != nil {
		return r, e
	}
	if current && d.EffectiveVersion != in.DocumentVersion {
		return r, presentationErr(ErrPresentationBasisStale)
	}
	if in.DocumentVersion > d.EffectiveVersion || detail.Effective == nil {
		return r, presentationErr(ErrPresentationBasisStale)
	}
	var f *DocumentVersion
	switch in.DocumentType {
	case DocumentTypeTradeContract:
		f, e = checkedDocumentVersion(d, in.DocumentVersion)
		if e == nil && (d.DocumentID != b.CurrentLCVersion.ContractDocumentID || in.DocumentVersion != b.CurrentLCVersion.ContractDocumentVersion || f.FileHash != b.CurrentLCVersion.ContractDocumentHash) {
			return r, presentationErr(ErrPresentationBasisStale)
		}
	case DocumentTypeBillOfLading:
		if d.DocumentID != b.BL.DocumentID || in.DocumentVersion != b.Effective.DocumentVersion {
			return r, presentationErr(ErrPresentationBasisStale)
		}
		f = detail.Effective
		r.EntityID = b.BL.BLID
		r.EntityVersion = b.Effective.Version
		r.EntityDataHash = b.Effective.DataHash
	case DocumentTypeCertificateOfOrigin:
		var c *OriginCertificate
		c, e = loadOriginMaster(o, o.Version)
		if e != nil {
			return r, e
		}
		var v *OriginVersion
		v, f, e = checkOriginDocumentVersion(o, c, d, in.DocumentVersion)
		if e == nil {
			r.EntityID = v.OriginID
			r.EntityVersion = v.Version
			r.EntityDataHash = v.DataHash
		}
	case DocumentTypeCustomsDeclaration:
		var c *CustomsDeclaration
		c, e = loadCustomsMaster(o, o.Version)
		if e != nil {
			return r, e
		}
		var v *CustomsVersion
		v, f, e = checkCustomsDocumentVersion(o, c, d, in.DocumentVersion)
		if e == nil {
			if current && v.BLRef != tradeBLRef(b.Effective) {
				return r, presentationErr(ErrPresentationBasisStale)
			}
			r.EntityID = v.DeclarationID
			r.EntityVersion = v.Version
			r.EntityDataHash = v.DataHash
		}
	}
	if e != nil {
		return r, e
	}
	if f == nil || f.Status != DocumentStatusApproved {
		return r, presentationErr(ErrPresentationBasisStale)
	}
	r.DocumentFile = f.DocumentFile
	return r, nil
}
func buildPresentationDocuments(o *TradeOrder, b *BLContext, inputs []PresentationDocumentInput, invoice *CommercialInvoiceInput, now int64) ([]PresentationDocumentRef, *CommercialInvoice, error) {
	if len(inputs) > 4 {
		return nil, nil, presentationErr(ErrInvalidArgument)
	}
	seen := map[string]bool{}
	out := make([]PresentationDocumentRef, 0, len(inputs))
	for _, in := range inputs {
		if seen[in.DocumentType] {
			return nil, nil, presentationErr(ErrPresentationDocumentDuplicate)
		}
		seen[in.DocumentType] = true
		r, e := resolvePresentationDocument(o, b, in, false)
		if e != nil {
			return nil, nil, e
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DocumentType < out[j].DocumentType })
	i, e := buildCommercialInvoice(o, invoice, now)
	return out, i, e
}
func presentationRequiredDocuments(l *LCVersion, docs []PresentationDocumentRef, i *CommercialInvoice) error {
	seen := map[string]bool{}
	for _, d := range docs {
		if seen[d.DocumentType] || !presentationDocType(d.DocumentType) {
			return tradeCorrupted()
		}
		seen[d.DocumentType] = true
	}
	if i != nil {
		seen[DocumentTypeCommercialInvoice] = true
	}
	for _, t := range l.RequiredDocuments {
		if !seen[t] {
			return presentationErr(ErrPresentationDocumentRequired)
		}
	}
	return nil
}
func validatePresentationDraftData(o *TradeOrder, a *LCPresentation) error {
	if a.Documents == nil || len(a.Documents) > 4 || validateReason(a.Remarks, false) != nil {
		return tradeCorrupted()
	}
	last := ""
	for _, r := range a.Documents {
		if !presentationDocType(r.DocumentType) || r.DocumentType <= last || r.ContractVersion != a.ContractVersion || validateID(r.DocumentID) != nil || r.DocumentVersion < 1 || !pdfHashPattern.MatchString(r.FileHash) {
			return tradeCorrupted()
		}
		last = r.DocumentType
		if r.DocumentType == DocumentTypeTradeContract {
			if r.EntityID != "" || r.EntityVersion != 0 || r.EntityDataHash != "" {
				return tradeCorrupted()
			}
		} else if validateID(r.EntityID) != nil || r.EntityVersion < 1 || !pdfHashPattern.MatchString(r.EntityDataHash) {
			return tradeCorrupted()
		}
	}
	if a.Invoice != nil {
		v, e := buildCommercialInvoice(o, &CommercialInvoiceInput{InvoiceNo: a.Invoice.InvoiceNo, IssueDate: a.Invoice.IssueDate, DocumentFile: a.Invoice.DocumentFile}, a.UpdatedAt)
		if e != nil || !reflect.DeepEqual(v, a.Invoice) {
			return tradeCorrupted()
		}
	}
	return nil
}
func requirePresentationEligibility(o *TradeOrder, a *LCPresentation, b *BLContext, at int64) (int64, error) {
	return validatePresentationEligibilityAt(o, a, b, at, at)
}
func validatePresentationEligibilityAt(o *TradeOrder, a *LCPresentation, b *BLContext, at, submittedAt int64) (int64, error) {
	if a.LCID != b.LC.LCID || a.LCVersion != b.CurrentLCVersion.Version || a.LCBasisHash != b.CurrentLCVersion.DataHash || a.BLID != b.BL.BLID || a.BLVersion != b.Effective.Version || a.BLBasisHash != b.Effective.DataHash {
		return 0, presentationErr(ErrPresentationBasisStale)
	}
	if b.LC.BeneficiaryStatus != LCBeneficiaryStatusAccepted {
		return 0, presentationErr(ErrLCBeneficiaryNotAccepted)
	}
	if b.LC.PendingAmendmentID != "" {
		return 0, presentationErr(ErrPendingLCAmendment)
	}
	if b.BL.Status != BLStatusIssued || b.BL.ConfirmationStatus != BLConfirmationAccepted || b.BL.TransferCount != 1 || b.BL.HolderID != o.BankID || b.BL.PendingAmendmentID != "" || b.BL.PendingTransferID != "" || b.BL.PendingSurrenderID != "" {
		return 0, presentationErr(ErrInvalidPresentationStatus)
	}
	if at < b.BL.UpdatedAt || at < b.LC.UpdatedAt || at < a.UpdatedAt {
		return 0, presentationErr(ErrInvalidPresentationTime)
	}
	if e := auditBLHistory(o, b.BL, b); e != nil {
		return 0, e
	}
	deadline, e := validatePresentationTime(b.CurrentLCVersion, b.Effective, submittedAt)
	if e != nil {
		return 0, e
	}
	if e = presentationRequiredDocuments(b.CurrentLCVersion, a.Documents, a.Invoice); e != nil {
		return 0, e
	}
	for _, r := range a.Documents {
		v, e := resolvePresentationDocument(o, b, PresentationDocumentInput{r.DocumentType, r.DocumentID, r.DocumentVersion}, true)
		if e != nil {
			return 0, e
		}
		if v != r {
			return 0, tradeCorrupted()
		}
	}
	if a.Invoice != nil && (a.Invoice.Amount != b.CurrentLCVersion.Amount || a.Invoice.Currency != b.CurrentLCVersion.Currency) {
		return 0, presentationErr(ErrInvalidCommercialInvoice)
	}
	return deadline, nil
}
func normalizePresentationDraft(d *PresentationDraftInput) {
	if d.Documents == nil {
		d.Documents = []PresentationDocumentInput{}
	}
	sort.Slice(d.Documents, func(i, j int) bool { return d.Documents[i].DocumentType < d.Documents[j].DocumentType })
	if d.Invoice != nil {
		d.Invoice.FileHash = strings.ToLower(d.Invoice.FileHash)
	}
}

// 校验已保存交单的信用证及提单依据
func validateStoredPresentationBasis(o *TradeOrder, a *LCPresentation, s *LCPresentationSnapshot) error {
	cv, e := tradeContract(o, a.ContractVersion)
	if e != nil {
		return e
	}
	if e = requireTradeIndexValue(KeyOrderLCUnique, o.OrderID, a.LCID); e != nil {
		return e
	}
	if e = requireTradeIndexValue(KeyOrderBLUnique, o.OrderID, a.BLID); e != nil {
		return e
	}
	master, e := loadLC(a.LCID)
	if e != nil {
		return blLinkedError(e)
	}
	if master.OrderID != o.OrderID || master.ContractVersion != a.ContractVersion || master.Version < a.LCVersion || master.Status != LCStatusIssued || master.BeneficiaryStatus != LCBeneficiaryStatusAccepted || master.ApplicantID != a.ImporterID || master.BeneficiaryID != a.ApplicantID || master.BankID != a.BankID {
		return tradeCorrupted()
	}
	l, e := loadLCVersion(a.LCID, a.LCVersion)
	if e != nil {
		return blLinkedError(e)
	}
	if l.OrderID != o.OrderID || l.ContractVersion != a.ContractVersion || l.DataHash != a.LCBasisHash || l.BeneficiaryID != o.ExporterID || l.BankID != o.BankID || l.ApplicantID != o.ImporterID || l.Amount != cv.OrderData.Amount || l.Currency != cv.OrderData.Currency {
		return tradeCorrupted()
	}
	b, e := loadBL(a.BLID)
	if e != nil {
		return blLinkedError(e)
	}
	if b.OrderID != o.OrderID || b.ContractVersion != a.ContractVersion || b.LCID != a.LCID || !validBLFormalMaster(b, o) {
		return tradeCorrupted()
	}
	v, e := loadBLVersion(b, a.BLVersion)
	if e != nil {
		return e
	}
	if v.DataHash != a.BLBasisHash {
		return tradeCorrupted()
	}
	at := a.UpdatedAt
	if s != nil {
		at = s.SubmittedAt
		deadline, e := validatePresentationTime(l, v, at)
		if e != nil || s.DeadlineAt != deadline || s.ContractDataHash != cv.OrderDataHash || s.Amount != l.Amount || s.Currency != l.Currency || s.OnBoardDate != v.OnBoardDate || s.LatestShipmentAt != l.LatestShipmentAt || s.ExpiryAt != l.ExpiryAt || s.PresentationDays != l.PresentationDays || presentationRequiredDocuments(l, s.Documents, s.Invoice) != nil {
			return tradeCorrupted()
		}
		if e = auditLCAcceptanceAt(b, master, l, at); e != nil {
			return e
		}
		if e = auditPresentationBLBasis(o, b, master, s); e != nil {
			return e
		}
	}
	if l.CreatedAt > at || v.CreatedAt > at || (a.Invoice != nil && a.Invoice.IssueDate > at) {
		return tradeCorrupted()
	}
	for _, r := range a.Documents {
		d, e := loadDocument(r.DocumentID)
		if e != nil {
			return blLinkedError(e)
		}
		if d.OrderID != o.OrderID || d.ContractVersion != a.ContractVersion || d.DocumentType != r.DocumentType {
			return tradeCorrupted()
		}
		f, e := checkedDocumentVersion(d, r.DocumentVersion)
		if e != nil {
			return blLinkedError(e)
		}
		if f.Status != DocumentStatusApproved || f.DocumentFile != r.DocumentFile || f.ReviewedAt > at {
			return tradeCorrupted()
		}
		switch r.DocumentType {
		case DocumentTypeTradeContract:
			if r.DocumentID != l.ContractDocumentID || r.DocumentVersion != l.ContractDocumentVersion || r.FileHash != l.ContractDocumentHash {
				return tradeCorrupted()
			}
		case DocumentTypeBillOfLading:
			if r.EntityID != b.BLID || r.EntityVersion != v.Version || r.EntityDataHash != v.DataHash || r.DocumentID != b.DocumentID || r.DocumentVersion != v.DocumentVersion || r.DocumentFile != v.DocumentFile {
				return tradeCorrupted()
			}
		case DocumentTypeCertificateOfOrigin:
			c, e := loadOriginMaster(o, a.ContractVersion)
			if e != nil {
				return tradeSpecializedLinked(e)
			}
			if c.OriginID != r.EntityID || c.DocumentID != r.DocumentID || r.EntityVersion != r.DocumentVersion {
				return tradeCorrupted()
			}
			x, file, e := checkOriginDocumentVersion(o, c, d, r.EntityVersion)
			if e != nil {
				return e
			}
			if x.DataHash != r.EntityDataHash || file.DocumentFile != r.DocumentFile || x.CreatedAt > at {
				return tradeCorrupted()
			}
		case DocumentTypeCustomsDeclaration:
			c, e := loadCustomsMaster(o, a.ContractVersion)
			if e != nil {
				return tradeSpecializedLinked(e)
			}
			if c.DeclarationID != r.EntityID || c.DocumentID != r.DocumentID || r.EntityVersion != r.DocumentVersion {
				return tradeCorrupted()
			}
			x, file, e := checkCustomsDocumentVersionMode(o, c, d, r.EntityVersion, true)
			if e != nil {
				return e
			}
			if x.DataHash != r.EntityDataHash || file.DocumentFile != r.DocumentFile || x.CreatedAt > at || (s != nil && x.BLRef != tradeBLRef(v)) {
				return tradeCorrupted()
			}

		}
	}
	return nil
}
