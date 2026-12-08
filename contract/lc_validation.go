package main

import (
	"errors"
	"sort"
	"strings"
	"unicode"
)

func normalizeLCTerms(t *LCTermsInput, now int64) error {
	return normalizeLCTermsAt(t, now, true)
}

func normalizeLCTermsAt(t *LCTermsInput, now int64, futureShipment bool) error {
	if t.ExpiryAt <= now {
		return errors.New(ErrInvalidLCExpiry)
	}
	if t.LatestShipmentAt <= 0 || (futureShipment && t.LatestShipmentAt <= now) || t.LatestShipmentAt > t.ExpiryAt {
		return errors.New(ErrInvalidLCShipmentDeadline)
	}
	if t.PresentationDays < 1 || t.PresentationDays > 365 {
		return errors.New(ErrInvalidLCPresentationPeriod)
	}
	if len(t.RequiredDocuments) < 1 || len(t.RequiredDocuments) > 5 {
		return errors.New(ErrInvalidLCRequiredDocuments)
	}
	seen := map[string]bool{}
	for _, d := range t.RequiredDocuments {
		switch d {
		case DocumentTypeTradeContract, DocumentTypeCommercialInvoice, DocumentTypeBillOfLading, DocumentTypeCertificateOfOrigin, DocumentTypeCustomsDeclaration:
		default:
			return errors.New(ErrInvalidLCRequiredDocuments)
		}
		if seen[d] {
			return errors.New(ErrInvalidLCRequiredDocuments)
		}
		seen[d] = true
	}
	sort.Strings(t.RequiredDocuments)
	t.AdditionalTerms = strings.TrimSpace(t.AdditionalTerms)
	if len(t.AdditionalTerms) > 4096 {
		return errors.New(ErrInvalidArgument)
	}
	return validateText(t.AdditionalTerms, 4096, false)
}
func normalizeLCFile(f *DocumentFile) error {
	f.FileHash = strings.ToLower(f.FileHash)
	if f.FileURI != "letters_of_credit/"+f.FileHash+".pdf" {
		return errors.New(ErrInvalidArgument)
	}
	if e := validatePDFInfo(f.FileHash, f.FileName, "contracts/"+f.FileHash+".pdf"); e != nil {
		return e
	}
	for _, r := range f.FileName {
		if unicode.IsControl(r) {
			return errors.New(ErrInvalidArgument)
		}
	}
	return nil
}
