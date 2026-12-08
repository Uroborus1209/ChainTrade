package main

import (
	"errors"
	"reflect"
)

func loadLCApplication(id string) (*LCApplication, error) {
	var a LCApplication
	ok, e := readJSONState(KeyLCApplication, id, &a)
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, errors.New(ErrLCApplicationNotFound)
	}
	if a.ApplicationID != id || validateID(a.OrderID) != nil || a.ContractVersion < 1 || a.Revision < 1 || a.CreatedAt <= 0 || a.UpdatedAt < a.CreatedAt {
		return nil, errors.New(ErrStateCorrupted)
	}
	if !validStoredLCApplication(&a) {
		return nil, errors.New(ErrStateCorrupted)
	}
	return &a, nil
}
func lcIndex(key, field string) (string, bool, error) {
	var id string
	ok, e := readJSONState(key, field, &id)
	if e == nil && ok && validateID(id) != nil {
		e = errors.New(ErrStateCorrupted)
	}
	return id, ok, e
}

func validStoredLCApplication(a *LCApplication) bool {
	if validateID(a.ApplicationID) != nil || validateID(a.ApplicantID) != nil || validateID(a.BeneficiaryID) != nil || validateID(a.BankID) != nil || a.Amount <= 0 || a.Currency == "" {
		return false
	}
	t := a.LCTermsInput
	t.RequiredDocuments = append([]string(nil), t.RequiredDocuments...)
	if normalizeLCTerms(&t, a.CreatedAt) != nil || !reflect.DeepEqual(t, a.LCTermsInput) {
		return false
	}
	submitted := a.SubmittedAt >= a.CreatedAt && a.SubmittedAt <= a.UpdatedAt && a.Revision >= 2
	reviewed := submitted && a.ReviewedAt >= a.SubmittedAt && a.ReviewedAt <= a.UpdatedAt && a.ReviewerID == a.BankID && a.Revision >= 3
	noReview := a.ReviewerID == "" && a.ReviewReason == "" && a.ReviewedAt == 0 && a.IssuedLCID == ""
	noWithdraw := a.WithdrawReason == "" && a.WithdrawnAt == 0
	switch a.Status {
	case LCApplicationStatusDraft:
		return a.SubmittedAt == 0 && noReview && noWithdraw
	case LCApplicationStatusPending:
		return submitted && noReview && noWithdraw
	case LCApplicationStatusApproved:
		return reviewed && noWithdraw && validateID(a.IssuedLCID) == nil && validateReason(a.ReviewReason, false) == nil
	case LCApplicationStatusRejected:
		return reviewed && noWithdraw && a.IssuedLCID == "" && validateReason(a.ReviewReason, true) == nil
	case LCApplicationStatusWithdrawn:
		return (a.SubmittedAt == 0 || submitted) && noReview && a.Revision >= 2 && a.WithdrawnAt >= a.CreatedAt && a.WithdrawnAt >= a.SubmittedAt && a.WithdrawnAt == a.UpdatedAt && validateReason(a.WithdrawReason, true) == nil
	}
	return false
}
