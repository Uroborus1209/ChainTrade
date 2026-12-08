package main

import (
	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
	"math"
)

func (c *CrossBorderTradeContract) reviewDocument(method string) protogo.Response {
	if method != "ApproveDocument" && method != "RejectDocument" {
		return sdk.Error(ErrInvalidMethod)
	}
	var r DocumentReviewRequest
	if err := decodeRequest(&r); err != nil {
		return sdk.Error(err.Error())
	}
	caller, err := getCallerIdentity()
	if err != nil {
		return sdk.Error(err.Error())
	}
	if err = requireRole(caller, RoleImporter); err != nil {
		return sdk.Error(err.Error())
	}
	ctx, err := newIdempotencyContext(caller, r.RequestID, method, r.OrderID, r)
	if err != nil {
		return sdk.Error(err.Error())
	}
	b, replay, err := checkIdempotency(ctx)
	if err != nil {
		return sdk.Error(err.Error())
	}
	if replay {
		return sdk.Success(b)
	}
	if err = validateID(r.DocumentID); err != nil {
		return sdk.Error(err.Error())
	}
	if r.ExpectedRevision < 1 {
		return sdk.Error(ErrInvalidArgument)
	}
	if err = validateReason(r.Reason, method == "RejectDocument"); err != nil {
		return sdk.Error(err.Error())
	}
	d, err := loadDocument(r.DocumentID)
	if err != nil {
		return sdk.Error(err.Error())
	}
	if d.OrderID != r.OrderID || d.DocumentType != DocumentTypeTradeContract {
		return sdk.Error(ErrPermissionDenied)
	}
	s, err := documentContractForRole(caller, d.OrderID, d.ContractVersion, RoleImporter)
	if err != nil {
		return sdk.Error(err.Error())
	}
	if d.Revision != r.ExpectedRevision {
		return sdk.Error(ErrRevisionConflict)
	}
	if d.Revision == math.MaxInt64 {
		return sdk.Error(ErrInternal)
	}
	if d.PendingVersion == 0 {
		return sdk.Error(ErrDocumentStatus)
	}
	old, err := loadDocumentVersion(d.DocumentID, d.PendingVersion)
	if err != nil {
		return sdk.Error(err.Error())
	}
	if old.Status != DocumentStatusPending {
		return sdk.Error(ErrDocumentStatus)
	}
	if old.SubmitterID == "" || old.SubmittedAt <= 0 || old.ReviewerID != "" || old.ReviewedAt != 0 {
		return sdk.Error(ErrStateCorrupted)
	}
	if old.Version == 1 && old.DocumentFile != originalDocumentFile(s) {
		return sdk.Error(ErrDocumentOriginalMismatch)
	}
	if d.EffectiveVersion != 0 {
		effective, err := loadDocumentVersion(d.DocumentID, d.EffectiveVersion)
		if err != nil {
			return sdk.Error(err.Error())
		}
		if effective.Status != DocumentStatusApproved {
			return sdk.Error(ErrStateCorrupted)
		}
	}
	if method == "ApproveDocument" {
		if err = checkDocumentCandidate(d, old.DocumentFile); err != nil {
			return sdk.Error(err.Error())
		}
	}

	tx, err := getTransactionInfo()
	if err != nil {
		return sdk.Error(err.Error())
	}
	v := *old
	v.ReviewerID = caller.IdentityID
	v.ReviewReason = r.Reason
	v.ReviewedAt = tx.Timestamp
	v.UpdatedAt = tx.Timestamp
	if method == "ApproveDocument" {
		v.Status = DocumentStatusApproved
		d.EffectiveVersion = v.Version
	} else {
		v.Status = DocumentStatusRejected
	}
	d.PendingVersion = 0
	d.Revision++
	d.UpdatedAt = tx.Timestamp
	b, err = saveDocumentOperation(ctx, d, &v, old, caller, tx, false, false)
	if err != nil {
		return sdk.Error(err.Error())
	}
	return sdk.Success(b)
}
