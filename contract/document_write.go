package main

import (
	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"unicode"
)

func normalizeDocumentFile(f *DocumentFile) error {
	f.FileHash = strings.ToLower(f.FileHash)
	if err := validatePDFInfo(f.FileHash, f.FileName, f.FileURI); err != nil {
		return err
	}
	for _, r := range f.FileName {
		if unicode.IsControl(r) {
			return errors.New(ErrInvalidArgument)
		}
	}
	return nil
}
func loadDocument(id string) (*TradeDocument, error) {
	var d TradeDocument
	ok, err := readJSONState(KeyDocument, id, &d)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New(ErrDocumentNotFound)
	}
	if validateID(d.DocumentID) != nil || validateID(d.OrderID) != nil || validateID(d.CreatorID) != nil || d.CreatedAt <= 0 || d.UpdatedAt < d.CreatedAt || d.LatestVersion > d.Revision || d.DocumentID != id || d.ContractVersion < 1 || d.Revision < 1 || d.LatestVersion < 1 || d.PendingVersion < 0 || d.EffectiveVersion < 0 || d.PendingVersion > d.LatestVersion || d.EffectiveVersion > d.LatestVersion || (d.PendingVersion != 0 && (d.PendingVersion != d.LatestVersion || d.PendingVersion == d.EffectiveVersion)) {
		return nil, errors.New(ErrStateCorrupted)
	}
	return &d, nil
}
func loadDocumentVersion(id string, v int64) (*DocumentVersion, error) {
	var r DocumentVersion
	ok, err := readJSONState(KeyDocumentVersion, versionField(id, v), &r)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New(ErrVersionNotFound)
	}
	if r.DocumentID != id || r.Version != v {
		return nil, errors.New(ErrStateCorrupted)
	}
	return &r, nil
}
func documentContract(caller *Identity, orderID string, version int64) (*OrderVersion, error) {
	return documentContractForRole(caller, orderID, version, RoleExporter)
}
func documentContractForRole(caller *Identity, orderID string, version int64, role string) (*OrderVersion, error) {
	o, err := loadOrder(orderID)
	if err != nil {
		return nil, err
	}
	switch role {
	case RoleExporter:
		err = requireOrderExporter(caller, o)
	case RoleImporter:
		err = requireOrderImporter(caller, o)
	default:
		err = errors.New(ErrPermissionDenied)
	}
	if err != nil {
		return nil, err
	}
	if err = requireOrderStatus(o, OrderStatusConfirmed, OrderStatusCompleted); err != nil {
		return nil, err
	}
	if version < 1 || version != o.Version {
		return nil, errors.New(ErrVersionConflict)
	}
	if err = validateCurrentOrderVersion(o); err != nil {
		return nil, err
	}
	return validateStoredOrderVersion(o)
}
func originalDocumentFile(s *OrderVersion) DocumentFile {
	return DocumentFile{s.OrderData.PDFHash, s.OrderData.PDFName, s.OrderData.PDFURI}
}
func saveDocumentOperation(ctx *IdempotencyContext, d *TradeDocument, v *DocumentVersion, old *DocumentVersion, caller *Identity, tx *TransactionInfo, create, newVersion bool) ([]byte, error) {
	h := DocumentHistory{DocumentID: d.DocumentID, DocumentVersion: v.Version, Revision: d.Revision, Action: ctx.Method, OperatorID: caller.IdentityID, OperatorRole: caller.Role, NewStatus: v.Status, NewFile: v.DocumentFile, Reason: v.ReviewReason, RequestID: ctx.RequestID, TxID: tx.TxID, Timestamp: tx.Timestamp}
	if old != nil {
		h.OldStatus = old.Status
		f := old.DocumentFile
		h.OldFile = &f
	}
	var err error
	if create {
		err = createJSONState(KeyDocument, d.DocumentID, d)
	} else {
		err = writeJSONState(KeyDocument, d.DocumentID, d)
	}
	if err != nil {
		return nil, err
	}
	field := versionField(d.DocumentID, v.Version)
	if newVersion {
		err = createJSONState(KeyDocumentVersion, field, v)
	} else {
		err = writeJSONState(KeyDocumentVersion, field, v)
	}
	if err != nil {
		return nil, err
	}
	if create {
		cf := versionField(d.OrderID, d.ContractVersion)
		for _, k := range [][2]string{{KeyOrderDocumentIndex, d.OrderID + ":" + d.DocumentID}, {KeyContractDocumentIndex, cf + ":" + d.DocumentID}, {KeyContractDocumentUnique, cf}} {
			if err = createJSONState(k[0], k[1], d.DocumentID); err != nil {
				return nil, err
			}
		}
	}
	if err = createJSONState(KeyDocumentHistory, versionField(d.DocumentID, d.Revision), &h); err != nil {
		return nil, err
	}
	r := DocumentOperationResult{OrderID: d.OrderID, DocumentID: d.DocumentID, ContractVersion: d.ContractVersion, Version: v.Version, EffectiveVersion: d.EffectiveVersion, PendingVersion: d.PendingVersion, Revision: d.Revision, Status: v.Status, RequestID: ctx.RequestID, TxID: tx.TxID}
	data, err := json.Marshal(r)
	if err != nil {
		return nil, errors.New(ErrJSONEncode)
	}
	err = createRequestRecord(&OrderRequestRecord{RequestID: ctx.RequestID, CallerID: ctx.CallerID, Method: ctx.Method, OrderID: ctx.OrderID, PayloadHash: ctx.PayloadHash, Result: string(data), TxID: tx.TxID, CreatedAt: tx.Timestamp})
	return data, err
}
func documentCaller() (*Identity, error) {
	c, e := getCallerIdentity()
	if e != nil {
		return nil, e
	}
	if e = requireRole(c, RoleExporter); e != nil {
		return nil, e
	}
	return c, nil
}
func (c *CrossBorderTradeContract) createDocument() protogo.Response {
	var r CreateDocumentRequest
	if e := decodeRequest(&r); e != nil {
		return sdk.Error(e.Error())
	}
	caller, e := documentCaller()
	if e != nil {
		return sdk.Error(e.Error())
	}
	ctx, e := newIdempotencyContext(caller, r.RequestID, "CreateDocument", r.OrderID, r)
	if e != nil {
		return sdk.Error(e.Error())
	}
	b, replay, e := checkIdempotency(ctx)
	if e != nil {
		return sdk.Error(e.Error())
	}
	if replay {
		return sdk.Success(b)
	}
	if e = validateID(r.DocumentID); e != nil {
		return sdk.Error(e.Error())
	}
	if r.DocumentType != DocumentTypeTradeContract {
		return sdk.Error(ErrPermissionDenied)
	}
	if e = normalizeDocumentFile(&r.DocumentFile); e != nil {
		return sdk.Error(e.Error())
	}
	s, e := documentContract(caller, r.OrderID, r.ContractVersion)
	if e != nil {
		return sdk.Error(e.Error())
	}
	if r.DocumentFile != originalDocumentFile(s) {
		return sdk.Error(ErrDocumentOriginalMismatch)
	}
	for _, k := range [][3]string{{KeyDocument, r.DocumentID, ErrDocumentExists}, {KeyContractDocumentUnique, versionField(r.OrderID, r.ContractVersion), ErrContractDocumentExists}} {
		ok, e := stateExists(k[0], k[1])
		if e != nil {
			return sdk.Error(e.Error())
		}
		if ok {
			return sdk.Error(k[2])
		}
	}
	tx, e := getTransactionInfo()
	if e != nil {
		return sdk.Error(e.Error())
	}
	d := TradeDocument{DocumentID: r.DocumentID, DocumentType: r.DocumentType, OrderID: r.OrderID, ContractVersion: r.ContractVersion, LatestVersion: 1, PendingVersion: 1, Revision: 1, CreatorID: caller.IdentityID, CreatedAt: tx.Timestamp, UpdatedAt: tx.Timestamp}
	v := DocumentVersion{DocumentID: d.DocumentID, Version: 1, DocumentFile: r.DocumentFile, Status: DocumentStatusDraft, CreatorID: caller.IdentityID, CreatedAt: tx.Timestamp, UpdatedAt: tx.Timestamp}
	b, e = saveDocumentOperation(ctx, &d, &v, nil, caller, tx, true, true)
	if e != nil {
		return sdk.Error(e.Error())
	}
	return sdk.Success(b)
}
func (c *CrossBorderTradeContract) mutateDocument(method string) protogo.Response {
	var r DocumentFileRequest
	var payload interface{}
	if method == "SubmitDocument" {
		if e := decodeRequest(&r.DocumentWriteRequest); e != nil {
			return sdk.Error(e.Error())
		}
		payload = r.DocumentWriteRequest
	} else {
		if e := decodeRequest(&r); e != nil {
			return sdk.Error(e.Error())
		}
		payload = r
	}
	caller, e := documentCaller()
	if e != nil {
		return sdk.Error(e.Error())
	}
	ctx, e := newIdempotencyContext(caller, r.RequestID, method, r.OrderID, payload)
	if e != nil {
		return sdk.Error(e.Error())
	}
	b, replay, e := checkIdempotency(ctx)
	if e != nil {
		return sdk.Error(e.Error())
	}
	if replay {
		return sdk.Success(b)
	}
	if e = validateID(r.DocumentID); e != nil {
		return sdk.Error(e.Error())
	}
	if r.ExpectedRevision < 1 {
		return sdk.Error(ErrInvalidArgument)
	}
	d, e := loadDocument(r.DocumentID)
	if e != nil {
		return sdk.Error(e.Error())
	}
	if d.OrderID != r.OrderID || d.DocumentType != DocumentTypeTradeContract {
		return sdk.Error(ErrPermissionDenied)
	}
	s, e := documentContract(caller, d.OrderID, d.ContractVersion)
	if e != nil {
		return sdk.Error(e.Error())
	}
	if d.Revision != r.ExpectedRevision {
		return sdk.Error(ErrRevisionConflict)
	}
	if d.Revision == math.MaxInt64 {
		return sdk.Error(ErrInternal)
	}
	old, e := loadDocumentVersion(d.DocumentID, d.LatestVersion)
	if e != nil {
		return sdk.Error(e.Error())
	}
	v := *old
	newVersion := method == "CreateDocumentVersion"
	if newVersion {
		if d.PendingVersion != 0 || (old.Status != DocumentStatusApproved && old.Status != DocumentStatusRejected) {
			return sdk.Error(ErrDocumentStatus)
		}
		if d.LatestVersion == math.MaxInt64 {
			return sdk.Error(ErrInternal)
		}
	} else if d.PendingVersion != old.Version || old.Status != DocumentStatusDraft {
		return sdk.Error(ErrDocumentStatus)
	}
	if method != "SubmitDocument" {
		if e = normalizeDocumentFile(&r.DocumentFile); e != nil {
			return sdk.Error(e.Error())
		}
		if r.FileHash == old.FileHash && !(newVersion && old.Status == DocumentStatusRejected && d.EffectiveVersion == 0) {
			return sdk.Error(ErrDocumentUnchanged)
		}
		if !newVersion && old.Version == 1 {
			return sdk.Error(ErrDocumentOriginalMismatch)
		}
	}
	candidate := r.DocumentFile
	if method == "SubmitDocument" {
		candidate = old.DocumentFile
	}
	if e = checkDocumentCandidate(d, candidate); e != nil {
		return sdk.Error(e.Error())
	}

	if method == "SubmitDocument" && old.Version == 1 && old.DocumentFile != originalDocumentFile(s) {
		return sdk.Error(ErrDocumentOriginalMismatch)
	}
	tx, e := getTransactionInfo()
	if e != nil {
		return sdk.Error(e.Error())
	}
	switch method {
	case "CreateDocumentVersion":
		d.LatestVersion++
		d.PendingVersion = d.LatestVersion
		v = DocumentVersion{DocumentID: d.DocumentID, Version: d.LatestVersion, DocumentFile: r.DocumentFile, Status: DocumentStatusDraft, CreatorID: caller.IdentityID, CreatedAt: tx.Timestamp}
	case "UpdateDocumentDraft":
		v.DocumentFile = r.DocumentFile
	case "SubmitDocument":
		v.Status = DocumentStatusPending
		v.SubmitterID = caller.IdentityID
		v.SubmittedAt = tx.Timestamp
	default:
		return sdk.Error(ErrInvalidMethod)
	}
	v.UpdatedAt = tx.Timestamp
	d.UpdatedAt = tx.Timestamp
	d.Revision++
	b, e = saveDocumentOperation(ctx, d, &v, old, caller, tx, false, newVersion)
	if e != nil {
		return sdk.Error(e.Error())
	}
	return sdk.Success(b)
}

func checkDocumentCandidate(d *TradeDocument, f DocumentFile) error {
	if d.EffectiveVersion == 0 {
		return nil
	}
	v, err := loadDocumentVersion(d.DocumentID, d.EffectiveVersion)
	if err != nil {
		return err
	}
	if v.Status != DocumentStatusApproved {
		return errors.New(ErrStateCorrupted)
	}
	if v.FileHash == f.FileHash {
		return errors.New(ErrDocumentUnchanged)
	}
	return nil
}
