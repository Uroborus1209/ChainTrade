package main

import (
	"errors"
	"strings"
	"unicode"
)

func normalizeBLFile(f *DocumentFile) error {
	f.FileHash = strings.ToLower(f.FileHash)
	if f.FileURI != "bills_of_lading/"+f.FileHash+".pdf" {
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
func normalizeBLTransport(t *BLTransportInput, o *TradeOrder, now int64) error {
	for _, x := range []struct {
		p        *string
		n        int
		required bool
	}{{&t.VesselName, 128, true}, {&t.VoyageNo, 64, true}, {&t.PortOfLoading, 128, true}, {&t.PortOfDischarge, 128, true}, {&t.PlaceOfIssue, 128, true}, {&t.PackageType, 64, true}, {&t.ShippingMarks, 512, false}, {&t.Remarks, 2048, false}, {&t.FreightTerm, 16, true}} {
		*x.p = strings.TrimSpace(*x.p)
		if len(*x.p) > x.n || validateText(*x.p, x.n, x.required) != nil {
			return errors.New(ErrInvalidArgument)
		}
	}
	if t.PortOfLoading != strings.TrimSpace(o.DeparturePort) || t.PortOfDischarge != strings.TrimSpace(o.DestinationPort) {
		return errors.New(ErrBLContractDataMismatch)
	}
	if t.OnBoardDate <= 0 || t.OnBoardDate > now {
		return errors.New(ErrInvalidBLOnBoardDate)
	}
	if t.PackageCount <= 0 || t.GrossWeightGram <= 0 || t.MeasurementCM3 < 0 || (t.FreightTerm != "PREPAID" && t.FreightTerm != "COLLECT") {
		return errors.New(ErrInvalidArgument)
	}
	if len(t.ContainerNumbers) > 100 || len(t.SealNumbers) > 100 || (len(t.SealNumbers) > 0 && len(t.SealNumbers) != len(t.ContainerNumbers)) {
		return errors.New(ErrInvalidArgument)
	}
	for _, a := range []*[]string{&t.ContainerNumbers, &t.SealNumbers} {
		if len(*a) == 0 {
			*a = nil
		}
		seen := map[string]bool{}
		for i, v := range *a {
			v = strings.TrimSpace(v)
			if len(v) > 64 || validateText(v, 64, true) != nil || seen[v] {
				return errors.New(ErrInvalidArgument)
			}
			seen[v] = true
			(*a)[i] = v
		}
	}
	return nil
}
func blVersionHash(v BLVersion) (string, error) { v.DataHash = ""; return hashJSON(v) }
func blDraftHash(d *BLDraftData) (string, error) {
	return hashJSON(struct {
		BLBusinessData
		DocumentFile
	}{d.BLBusinessData, d.DocumentFile})
}
