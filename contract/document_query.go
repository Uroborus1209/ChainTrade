package main

import (
	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
	"encoding/json"
	"errors"
	"math"
	"strings"
)

type DocumentQueryRequest struct {
	OrderID       string `json:"order_id"`
	DocumentID    string `json:"document_id"`
	Version       int64  `json:"version"`
	StartVersion  int64  `json:"start_version"`
	StartRevision int64  `json:"start_revision"`
	Limit         int64  `json:"limit"`
	Cursor        string `json:"cursor"`
	FileHash      string `json:"file_hash"`
}
type DocumentDetailResult struct {
	Document          *TradeDocument   `json:"document"`
	Latest            *DocumentVersion `json:"latest"`
	Effective         *DocumentVersion `json:"effective"`
	Pending           *DocumentVersion `json:"pending"`
	IsCurrentContract bool             `json:"is_current_contract"`
}
type DocumentVersionQueryResult struct {
	DocumentVersion
	IsEffective       bool `json:"is_effective"`
	IsCurrentContract bool `json:"is_current_contract"`
}
type DocumentHashResult struct {
	DocumentID        string `json:"document_id"`
	DocumentVersion   int64  `json:"document_version"`
	ContractVersion   int64  `json:"contract_version"`
	StoredHash        string `json:"stored_hash"`
	ProvidedHash      string `json:"provided_hash"`
	Matched           bool   `json:"matched"`
	Status            string `json:"status"`
	IsEffective       bool   `json:"is_effective"`
	IsCurrentContract bool   `json:"is_current_contract"`
}

func documentQueryResponse(v interface{}) protogo.Response {
	b, e := json.Marshal(v)
	if e != nil {
		return sdk.Error(ErrJSONEncode)
	}
	return sdk.Success(b)
}
func checkedDocumentVersion(d *TradeDocument, n int64) (*DocumentVersion, error) {
	if n < 1 || n > d.LatestVersion {
		return nil, errors.New(ErrVersionNotFound)
	}
	v, e := loadDocumentVersion(d.DocumentID, n)
	if e != nil {
		if e.Error() == ErrVersionNotFound {
			return nil, errors.New(ErrStateCorrupted)
		}
		return nil, e
	}
	f := v.DocumentFile
	normalize := normalizeDocumentFile
	if d.DocumentType == DocumentTypeBillOfLading {
		normalize = normalizeBLFile
	} else if d.DocumentType == DocumentTypeCertificateOfOrigin {
		normalize = normalizeOriginFile
	} else if d.DocumentType == DocumentTypeCustomsDeclaration {
		normalize = normalizeCustomsFile
	}
	if normalize(&f) != nil || f != v.DocumentFile {
		return nil, errors.New(ErrStateCorrupted)
	}
	switch v.Status {
	case DocumentStatusDraft, DocumentStatusPending:
		if n != d.PendingVersion {
			return nil, errors.New(ErrStateCorrupted)
		}
	case DocumentStatusApproved, DocumentStatusRejected:
		if n == d.PendingVersion {
			return nil, errors.New(ErrStateCorrupted)
		}
	default:
		return nil, errors.New(ErrStateCorrupted)
	}
	if n == d.EffectiveVersion && v.Status != DocumentStatusApproved {
		return nil, errors.New(ErrStateCorrupted)
	}
	if validateID(v.CreatorID) != nil || v.CreatedAt <= 0 || v.UpdatedAt < v.CreatedAt {
		return nil, errors.New(ErrStateCorrupted)
	}
	if v.Status == DocumentStatusDraft {
		if v.SubmitterID != "" || v.SubmittedAt != 0 {
			return nil, errors.New(ErrStateCorrupted)
		}
	} else if validateID(v.SubmitterID) != nil || v.SubmittedAt < v.CreatedAt || v.SubmittedAt > v.UpdatedAt {
		return nil, errors.New(ErrStateCorrupted)
	}
	if v.Status == DocumentStatusApproved || v.Status == DocumentStatusRejected {
		if validateID(v.ReviewerID) != nil || v.ReviewedAt < v.SubmittedAt || v.ReviewedAt > v.UpdatedAt || validateReason(v.ReviewReason, v.Status == DocumentStatusRejected) != nil {
			return nil, errors.New(ErrStateCorrupted)
		}
	} else if v.ReviewerID != "" || v.ReviewedAt != 0 || v.ReviewReason != "" {
		return nil, errors.New(ErrStateCorrupted)
	}
	if v.Status == DocumentStatusApproved && n > d.EffectiveVersion {
		return nil, errors.New(ErrStateCorrupted)
	}
	return v, nil
}
func documentDetail(o *TradeOrder, id string) (*DocumentDetailResult, error) {
	d, e := loadDocument(id)
	if e != nil {
		return nil, e
	}
	if d.OrderID != o.OrderID {
		return nil, errors.New(ErrPermissionDenied)
	}
	if d.DocumentType == DocumentTypeBillOfLading {
		return blDocumentDetail(o, d)
	}
	if d.DocumentType == DocumentTypeCertificateOfOrigin {
		return originDocumentDetail(o, d)
	}
	if d.DocumentType == DocumentTypeCustomsDeclaration {
		return customsDocumentDetail(o, d)
	}
	if d.DocumentType != DocumentTypeTradeContract || d.ContractVersion > o.Version || d.LatestVersion > d.Revision || d.Revision == math.MaxInt64 {
		return nil, errors.New(ErrStateCorrupted)
	}
	s, e := loadOrderVersion(o.OrderID, d.ContractVersion)
	if e != nil {
		return nil, e
	}
	if e = validateOrderVersionRecord(o, s, d.ContractVersion); e != nil {
		return nil, e
	}
	cf := versionField(o.OrderID, d.ContractVersion)
	for _, k := range [][2]string{{KeyContractDocumentUnique, cf}, {KeyContractDocumentIndex, cf + ":" + id}, {KeyOrderDocumentIndex, o.OrderID + ":" + id}} {
		var stored string
		ok, err := readJSONState(k[0], k[1], &stored)
		if err != nil {
			return nil, err
		}
		if !ok || stored != id {
			return nil, errors.New(ErrStateCorrupted)
		}
	}
	initial, e := checkedDocumentVersion(d, 1)
	if e != nil {
		return nil, e
	}
	if initial.DocumentFile != originalDocumentFile(s) {
		return nil, errors.New(ErrStateCorrupted)
	}

	r := &DocumentDetailResult{Document: d, IsCurrentContract: d.ContractVersion == o.Version}
	r.Latest, e = checkedDocumentVersion(d, d.LatestVersion)
	if e != nil {
		return nil, e
	}
	if d.EffectiveVersion > 0 {
		r.Effective, e = checkedDocumentVersion(d, d.EffectiveVersion)
		if e != nil {
			return nil, e
		}
	}
	if d.PendingVersion > 0 {
		r.Pending, e = checkedDocumentVersion(d, d.PendingVersion)
		if e != nil {
			return nil, e
		}
	}
	return r, nil
}
func (c *CrossBorderTradeContract) queryDocument(method string) protogo.Response {
	var q DocumentQueryRequest
	if e := decodeRequest(&q); e != nil {
		return sdk.Error(e.Error())
	}
	o, e := authorizeOrderQuery(q.OrderID)
	if e != nil {
		return sdk.Error(e.Error())
	}
	if method == "ListOrderDocuments" {
		return listOrderDocumentsQuery(o, q)
	}
	if validateID(q.DocumentID) != nil {
		return sdk.Error(ErrInvalidArgument)
	}
	detail, e := documentDetail(o, q.DocumentID)
	if e != nil {
		return sdk.Error(e.Error())
	}
	d := detail.Document
	switch method {
	case "GetDocument":
		return documentQueryResponse(detail)
	case "GetDocumentVersion", "VerifyDocumentHash":
		if q.Version < 1 {
			return sdk.Error(ErrInvalidArgument)
		}
		v, e := checkedTradeDocumentVersion(o, d, q.Version)
		if e != nil {
			return sdk.Error(e.Error())
		}
		effective := q.Version == d.EffectiveVersion
		if method == "GetDocumentVersion" {
			return documentQueryResponse(DocumentVersionQueryResult{*v, effective, detail.IsCurrentContract})
		}
		hash := strings.ToLower(q.FileHash)
		if e := validatePDFHash(hash); e != nil {
			return sdk.Error(e.Error())
		}
		return documentQueryResponse(DocumentHashResult{d.DocumentID, v.Version, d.ContractVersion, v.FileHash, hash, v.FileHash == hash, v.Status, effective, detail.IsCurrentContract})
	case "ListDocumentVersions", "GetDocumentHistory":
		limit, e := normalizeQueryLimit(q.Limit)
		if e != nil {
			return sdk.Error(e.Error())
		}
		start, total := q.StartVersion, d.LatestVersion
		if method == "GetDocumentHistory" {
			start, total = q.StartRevision, d.Revision
		}
		if start == 0 {
			start = 1
		}
		if start < 1 || start > total+1 {
			return sdk.Error(ErrInvalidArgument)
		}
		items := make([]interface{}, 0)
		n := start
		for ; n <= total && int64(len(items)) < limit; n++ {
			if method == "ListDocumentVersions" {
				v, e := checkedTradeDocumentVersion(o, d, n)
				if e != nil {
					return sdk.Error(e.Error())
				}
				items = append(items, DocumentVersionQueryResult{*v, n == d.EffectiveVersion, detail.IsCurrentContract})
			} else {
				var h DocumentHistory
				ok, e := readJSONState(KeyDocumentHistory, versionField(d.DocumentID, n), &h)
				if e != nil {
					return sdk.Error(e.Error())
				}
				if !ok || h.DocumentID != d.DocumentID || h.Revision != n || h.DocumentVersion < 1 || h.DocumentVersion > d.LatestVersion {
					return sdk.Error(ErrStateCorrupted)
				}
				if d.DocumentType == DocumentTypeCertificateOfOrigin || d.DocumentType == DocumentTypeCustomsDeclaration {
					if _, e := checkedTradeDocumentVersion(o, d, n); e != nil {
						return sdk.Error(e.Error())
					}
				}
				if !validDocumentHistory(&h) {
					return sdk.Error(ErrStateCorrupted)
				}
				items = append(items, h)
			}
		}
		next := int64(0)
		if len(items) > 0 {
			next = n
		}
		r := map[string]interface{}{"document_id": d.DocumentID, "total": total, "items": items, "has_more": n <= total}
		if method == "ListDocumentVersions" {
			r["start_version"] = start
			r["next_version"] = next
		} else {
			r["start_revision"] = start
			r["next_revision"] = next
		}
		return documentQueryResponse(r)
	}
	return sdk.Error(ErrInvalidMethod)
}
func listOrderDocumentsQuery(o *TradeOrder, q DocumentQueryRequest) protogo.Response {
	limit, e := normalizeQueryLimit(q.Limit)
	if e != nil {
		return sdk.Error(e.Error())
	}
	if q.Cursor != "" && validateID(q.Cursor) != nil {
		return sdk.Error(ErrInvalidArgument)
	}
	prefix := o.OrderID + ":"
	start := prefix + q.Cursor
	it, e := newLogicalIterator(KeyOrderDocumentIndex, start, o.OrderID+";")
	if e != nil {
		return sdk.Error(ErrStateRead)
	}
	items := make([]DocumentDetailResult, 0)
	more := false
	next := ""
	var failure error
	for it.HasNext() {
		k, f, b, e := it.Next()
		if e != nil {
			failure = logicalIteratorReadError(e)
			break
		}
		if k != KeyOrderDocumentIndex || !strings.HasPrefix(f, prefix) {
			failure = errors.New(ErrStateCorrupted)
			break
		}
		id := strings.TrimPrefix(f, prefix)
		var stored string
		if validateID(id) != nil || json.Unmarshal(b, &stored) != nil || stored != id {
			failure = errors.New(ErrStateCorrupted)
			break
		}
		if id <= q.Cursor {
			continue
		}
		r, e := documentDetail(o, id)
		if e != nil {
			if e.Error() == ErrDocumentNotFound || e.Error() == ErrPermissionDenied {
				e = errors.New(ErrStateCorrupted)
			}
			failure = e
			break
		}
		if int64(len(items)) == limit {
			more = true
			break
		}
		items = append(items, *r)
		next = id
	}
	closed, e := it.Close()
	if failure != nil {
		return sdk.Error(failure.Error())
	}
	if e != nil || !closed {
		return sdk.Error(ErrStateRead)
	}
	if !more {
		next = ""
	}
	return documentQueryResponse(map[string]interface{}{"order_id": o.OrderID, "items": items, "has_more": more, "next_cursor": next})
}

func validDocumentHistory(h *DocumentHistory) bool {
	if h == nil {
		return false
	}
	if h.Action == "ApproveCustomsApplication" {
		return validCustomsDocumentHistory(h)
	}
	if h.Action == "ApproveOriginApplication" {
		return validOriginDocumentHistory(h)
	}
	if h.Action == "ApproveBLAmendment" {
		if h.OldFile == nil {
			return false
		}
		f, old := h.NewFile, *h.OldFile
		return h.Revision > 1 && h.DocumentVersion == h.Revision && h.OperatorRole == RoleExporter && validateID(h.OperatorID) == nil && validateID(h.RequestID) == nil && h.TxID != "" && h.Timestamp > 0 && h.OldStatus == DocumentStatusApproved && h.NewStatus == DocumentStatusApproved && validateReason(h.Reason, false) == nil && normalizeBLFile(&f) == nil && f == h.NewFile && normalizeBLFile(&old) == nil && old == *h.OldFile && f.FileHash != old.FileHash
	}

	if h.Action == "IssueBL" {
		f := h.NewFile
		return h.Revision == 1 && h.DocumentVersion == 1 && h.OperatorRole == RoleCarrier && validateID(h.OperatorID) == nil && validateID(h.RequestID) == nil && h.TxID != "" && h.Timestamp > 0 && h.OldFile == nil && h.OldStatus == "" && h.NewStatus == DocumentStatusApproved && h.Reason == "" && normalizeBLFile(&f) == nil && f == h.NewFile
	}
	if validateID(h.OperatorID) != nil || validateID(h.RequestID) != nil || h.TxID == "" || h.Timestamp <= 0 {
		return false
	}
	f := h.NewFile
	if normalizeDocumentFile(&f) != nil || f != h.NewFile {
		return false
	}
	if h.OldFile != nil {
		f = *h.OldFile
		if normalizeDocumentFile(&f) != nil || f != *h.OldFile {
			return false
		}
	}
	role, old, next := RoleExporter, "", DocumentStatusDraft
	switch h.Action {
	case "CreateDocument":
		if h.OldFile != nil || h.Revision != 1 || h.DocumentVersion != 1 {
			return false
		}
	case "UpdateDocumentDraft":
		old = DocumentStatusDraft
	case "CreateDocumentVersion":
		old = h.OldStatus
		if old != DocumentStatusApproved && old != DocumentStatusRejected {
			return false
		}
	case "SubmitDocument":
		old, next = DocumentStatusDraft, DocumentStatusPending
	case "ApproveDocument":
		role, old, next = RoleImporter, DocumentStatusPending, DocumentStatusApproved
	case "RejectDocument":
		role, old, next = RoleImporter, DocumentStatusPending, DocumentStatusRejected
	default:
		return false
	}
	if old != "" && h.OldFile == nil {
		return false
	}
	if role == RoleImporter {
		if validateReason(h.Reason, next == DocumentStatusRejected) != nil {
			return false
		}
	} else if h.Reason != "" {
		return false
	}
	return h.OperatorRole == role && h.OldStatus == old && h.NewStatus == next
}
