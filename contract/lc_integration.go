package main

import (
	"errors"
	"reflect"
)

const (
	ErrLCExpired                = "ERR_LC_EXPIRED"
	ErrLCBeneficiaryNotAccepted = "ERR_LC_BENEFICIARY_NOT_ACCEPTED"
)

// 加载信用证只读上下文
func loadOrderLCContext(o *TradeOrder) (*LetterOfCredit, *LCVersion, error) {
	bad := errors.New(ErrStateCorrupted)
	if err := validateCurrentOrderVersion(o); err != nil {
		return nil, nil, err
	}
	id, ok, err := lcIndex(KeyOrderLCUnique, o.OrderID)
	if err != nil {
		return nil, nil, err
	}
	if ok != o.LCOpened {
		return nil, nil, bad
	}
	if !ok {
		return nil, nil, errors.New(ErrLCNotFound)
	}
	l, err := loadLC(id)
	if err != nil {
		if err.Error() == ErrLCNotFound {
			err = bad
		}
		return nil, nil, err
	}
	if l.OrderID != o.OrderID || l.ContractVersion != o.Version || l.ApplicantID != o.ImporterID || l.BeneficiaryID != o.ExporterID || l.BankID != o.BankID || l.Status != LCStatusIssued || l.ClosedAt != 0 {
		return nil, nil, bad
	}
	a, err := loadLCApplication(l.ApplicationID)
	if err != nil {
		if err.Error() == ErrLCApplicationNotFound {
			err = bad
		}
		return nil, nil, err
	}
	if a.Status != LCApplicationStatusApproved || a.IssuedLCID != id || a.OrderID != o.OrderID || a.ContractVersion != o.Version || a.ApplicantID != l.ApplicantID || a.BeneficiaryID != l.BeneficiaryID || a.BankID != l.BankID || a.Amount != o.Amount || a.Currency != o.Currency || a.ReviewedAt != l.IssuedAt {
		return nil, nil, bad
	}
	ix, exists, err := lcIndex(KeyOrderLCApplicationIndex, o.OrderID+":"+a.ApplicationID)
	if err != nil {
		return nil, nil, err
	}
	if !exists || ix != a.ApplicationID {
		return nil, nil, bad
	}
	_, exists, err = lcIndex(KeyContractPendingLCApplication, versionField(o.OrderID, o.Version))
	if err != nil {
		return nil, nil, err
	}
	if exists {
		return nil, nil, bad
	}
	v, err := loadLCVersion(id, l.Version)
	if err != nil {
		return nil, nil, err
	}
	first := v
	if l.Version > 1 {
		first, err = loadLCVersion(id, 1)
		if err != nil {
			return nil, nil, err
		}
	}
	for _, s := range []*LCVersion{first, v} {
		if s.OrderID != o.OrderID || s.ContractVersion != o.Version || s.ApplicantID != l.ApplicantID || s.BeneficiaryID != l.BeneficiaryID || s.BankID != l.BankID || s.Amount != o.Amount || s.Currency != o.Currency || s.CreatedAt < l.IssuedAt || s.CreatedAt > l.UpdatedAt || s.TxID == "" {
			return nil, nil, bad
		}
	}
	if first.CreatedAt != l.IssuedAt || first.OperatorID != l.BankID || first.Operation != OperationOpenLC || first.AmendmentID != "" || !reflect.DeepEqual(first.LCBusinessData, a.LCBusinessData) || v.ContractDocumentID != first.ContractDocumentID || v.ContractDocumentVersion != first.ContractDocumentVersion || v.ContractDocumentHash != first.ContractDocumentHash {
		return nil, nil, bad
	}
	contractDoc, err := loadDocument(first.ContractDocumentID)
	if err != nil {
		return nil, nil, err
	}
	if contractDoc.DocumentType != DocumentTypeTradeContract || contractDoc.OrderID != o.OrderID {
		return nil, nil, bad
	}
	d, err := documentDetail(o, first.ContractDocumentID)
	if err != nil {
		return nil, nil, err
	}
	if !d.IsCurrentContract || first.ContractDocumentVersion < 1 || first.ContractDocumentVersion > d.Document.EffectiveVersion {
		return nil, nil, bad
	}
	f, err := checkedDocumentVersion(d.Document, first.ContractDocumentVersion)
	if err != nil {
		return nil, nil, err
	}
	if f.Status != DocumentStatusApproved || f.FileHash != first.ContractDocumentHash || f.ReviewedAt > l.IssuedAt || f.ReviewerID != l.ApplicantID {
		return nil, nil, bad
	}
	if l.Version > 1 {
		if l.BeneficiaryStatus != LCBeneficiaryStatusAccepted || v.Operation != "AcceptLCAmendment" || v.OperatorID != l.BeneficiaryID {
			return nil, nil, bad
		}
		m, err := loadLCAmendment(v.AmendmentID)
		if err != nil {
			return nil, nil, err
		}
		if m.Status != LCAmendmentStatusAccepted || m.LCID != id || m.OrderID != o.OrderID || m.NewVersion != v.Version || m.ApplicantID != l.ApplicantID || m.BankReviewerID != l.BankID || m.BeneficiaryID != l.BeneficiaryID || m.BeneficiaryAt != v.CreatedAt || !reflect.DeepEqual(m.ProposedData, v.LCBusinessData) || m.ProposedFile != v.DocumentFile {
			return nil, nil, bad
		}
		ix, ok, err := lcIndex(KeyLCAmendmentIndex, id+":"+m.AmendmentID)
		if err != nil {
			return nil, nil, err
		}
		if !ok || ix != m.AmendmentID {
			return nil, nil, bad
		}
	}
	return l, v, nil
}

func lcIsExpired(v *LCVersion, now int64) bool { return now >= v.ExpiryAt }

// 校验签发提单所需的信用证条件
func requireLCForBillOfLading(o *TradeOrder, now int64) error {
	if err := requireOrderStatus(o, OrderStatusConfirmed); err != nil {
		return err
	}
	l, v, err := loadOrderLCContext(o)
	if err != nil {
		return err
	}
	if now <= 0 || now < l.UpdatedAt {
		return errors.New(ErrStateCorrupted)
	}
	if l.BeneficiaryStatus != LCBeneficiaryStatusAccepted {
		return errors.New(ErrLCBeneficiaryNotAccepted)
	}
	if lcIsExpired(v, now) {
		return errors.New(ErrLCExpired)
	}
	return nil
}
