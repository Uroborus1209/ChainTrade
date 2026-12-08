package main

import (
	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
	"encoding/json"
	"errors"
	"math"
	"strings"
)

type BLQueryRequest struct {
	OrderID       string `json:"order_id"`
	BLID          string `json:"bl_id"`
	Version       int64  `json:"version"`
	AmendmentID   string `json:"amendment_id"`
	TransferID    string `json:"transfer_id"`
	SurrenderID   string `json:"surrender_id"`
	StartVersion  int64  `json:"start_version"`
	StartRevision int64  `json:"start_revision"`
	Cursor        string `json:"cursor"`
	Limit         int64  `json:"limit"`
	FileHash      string `json:"file_hash"`
	DataHash      string `json:"data_hash"`
}
type BLDetailResult struct {
	BL                *BillOfLading `json:"bl"`
	Draft             *BLDraftData  `json:"draft,omitempty"`
	Effective         *BLVersion    `json:"effective_version,omitempty"`
	PendingAmendment  *BLAmendment  `json:"pending_amendment,omitempty"`
	PendingTransfer   *BLTransfer   `json:"pending_transfer,omitempty"`
	PendingSurrender  *BLSurrender  `json:"pending_surrender,omitempty"`
	IsCurrentContract bool          `json:"is_current_contract"`
	IsContentLocked   bool          `json:"is_content_locked"`
	IsTransferable    bool          `json:"is_transferable"`
	IsSurrenderable   bool          `json:"is_surrenderable"`
}

func authorizeBLQuery(id string) (*TradeOrder, error) {
	if validateID(id) != nil {
		return nil, errors.New(ErrInvalidArgument)
	}
	caller, e := getCallerIdentity()
	if e != nil {
		return nil, e
	}
	o, e := loadOrder(id)
	if e != nil {
		return nil, e
	}
	switch caller.Role {
	case RoleExporter:
		e = requireOrderExporter(caller, o)
	case RoleImporter:
		e = requireOrderImporter(caller, o)
	case RoleCarrier:
		e = requireOrderCarrier(caller, o)
	case RoleBank:
		e = requireOrderBank(caller, o)
	default:
		e = errors.New(ErrPermissionDenied)
	}
	if e != nil {
		return nil, e
	}
	return o, nil
}

// 查询提单草稿及对应合同快照
func queryBLDraft(o *TradeOrder, b *BillOfLading) (*BLDraftData, error) {
	bad := errors.New(ErrStateCorrupted)
	if b.ContractVersion > o.Version || b.Version != 0 || (b.Status != BLStatusDraft && b.Status != BLStatusWithdrawn) {
		return nil, bad
	}
	s, e := loadOrderVersion(o.OrderID, b.ContractVersion)
	if e != nil {
		return nil, blLinkedError(e)
	}
	if e = validateOrderVersionRecord(o, s, b.ContractVersion); e != nil {
		return nil, e
	}
	old := *o
	old.Version = b.ContractVersion
	old.OrderBusinessData = s.OrderData.OrderBusinessData
	m := *b
	m.Status = BLStatusDraft
	m.WithdrawnAt = 0
	if !validBLDraftMaster(&m, &old) {
		return nil, bad
	}
	d, e := loadBLDraft(b)
	if e != nil {
		return nil, e
	}
	if !validBLStoredData(d.BLBusinessData, d.DocumentFile, &old, d.UpdatedAt) {
		return nil, bad
	}
	id, exists, e := lcIndex(KeyContractPendingBLDraft, versionField(o.OrderID, b.ContractVersion))
	if e != nil {
		return nil, e
	}
	if b.Status == BLStatusDraft {
		if !exists || id != b.BLID || b.WithdrawnAt != 0 || (o.BLIssued && b.ContractVersion == o.Version) {
			return nil, bad
		}
		return checkedBLDraft(b, &old)
	}
	if (exists && id == b.BLID) || b.WithdrawnAt != b.UpdatedAt || b.WithdrawnAt < d.UpdatedAt || b.Revision < 2 {
		return nil, bad
	}
	h, e := queryBLHistoryRecord(b, b.Revision)
	if e != nil {
		return nil, e
	}
	hash, e := blDraftHash(d)
	if e != nil {
		return nil, e
	}
	if h.Action != "WithdrawBLDraft" || h.OldStatus != BLStatusDraft || h.NewStatus != BLStatusWithdrawn || h.OldDataHash != hash || h.NewDataHash != hash || validateReason(h.Reason, true) != nil {
		return nil, bad
	}
	return d, nil
}
func queryBLDetail(o *TradeOrder, b *BillOfLading) (*BLDetailResult, *BLContext, error) {
	if b.OrderID != o.OrderID {
		return nil, nil, errors.New(ErrPermissionDenied)
	}
	if e := blRequireIndex(KeyOrderBLIndex, o.OrderID+":"+b.BLID, b.BLID); e != nil {
		return nil, nil, e
	}
	r := &BLDetailResult{BL: b, IsCurrentContract: b.ContractVersion == o.Version}
	if b.Version == 0 {
		d, e := queryBLDraft(o, b)
		if e != nil {
			return nil, nil, e
		}
		r.Draft = d
		r.IsContentLocked = b.Status != BLStatusDraft || !r.IsCurrentContract || o.Status != OrderStatusConfirmed
		return r, nil, nil
	}
	c, e := loadOrderBLContext(o)
	if e != nil {
		return nil, nil, blLinkedError(e)
	}
	if c.BL.BLID != b.BLID {
		return nil, nil, errors.New(ErrStateCorrupted)
	}
	r.Effective = c.Effective
	r.Draft, e = loadBLDraft(b)
	if e != nil {
		return nil, nil, e
	}
	if b.PendingAmendmentID != "" {
		r.PendingAmendment, e = loadBLAmendment(b, b.PendingAmendmentID)
		if e != nil {
			return nil, nil, blLinkedError(e)
		}
	}
	if b.PendingTransferID != "" {
		r.PendingTransfer, e = loadBLTransfer(b, b.PendingTransferID)
		if e != nil {
			return nil, nil, blLinkedError(e)
		}
	}
	if b.PendingSurrenderID != "" {
		r.PendingSurrender, e = loadBLSurrender(b, b.PendingSurrenderID)
		if e != nil {
			return nil, nil, blLinkedError(e)
		}
	}
	r.IsContentLocked = b.Status != BLStatusIssued || b.TransferCount > 0 || o.Status != OrderStatusConfirmed
	if _, e = readCustomsRelease(o); e == nil {
		r.IsContentLocked = true
	} else if e.Error() != ErrCustomsReleaseRequired {
		return nil, nil, e
	}
	ready := o.Status == OrderStatusConfirmed && b.Status == BLStatusIssued && b.ConfirmationStatus == BLConfirmationAccepted && blPendingError(b) == nil
	r.IsTransferable = ready && b.TransferCount == 0 && b.HolderID == b.ExporterID
	if ready && b.TransferCount == 1 && b.HolderID == b.BankID {
		s, err := settlementForBL(b, c.Effective)
		if err != nil {
			return nil, nil, err
		}
		r.IsTransferable = s != nil
	}
	r.IsSurrenderable = ready && b.TransferCount == 2 && b.HolderID == b.ImporterID
	return r, c, nil
}
func queryBLVersion(o *TradeOrder, c *BLContext, n int64) (*BLVersion, error) {
	if n < 1 {
		return nil, errors.New(ErrInvalidArgument)
	}
	if c == nil || n > c.BL.Version {
		return nil, errors.New(ErrVersionNotFound)
	}
	v, _, e := checkBLDocumentVersion(o, c.BL, c.Document.Document, c.BasisLC, n)
	return v, blLinkedError(e)
}

// 查询提单操作历史及前序记录
func queryBLHistoryRecord(b *BillOfLading, n int64) (*BLHistory, error) {
	return queryBLHistoryRecordMode(b, n, true)
}
func queryBLHistoryRecordMode(b *BillOfLading, n int64, allowSecond bool) (*BLHistory, error) {
	bad := errors.New(ErrStateCorrupted)
	var h BLHistory
	ok, e := readJSONState(KeyBLHistory, versionField(b.BLID, n), &h)
	if e != nil {
		return nil, e
	}
	if !ok || h.BLID != b.BLID || h.OrderID != b.OrderID || h.Revision != n || h.Timestamp < b.CreatedAt || h.Timestamp > b.UpdatedAt || validateID(h.RequestID) != nil || h.TxID == "" || validateReason(h.Reason, false) != nil || h.OldVersion < 0 || h.NewVersion < h.OldVersion || h.NewVersion > b.Version || validatePDFHash(h.NewDataHash) != nil || (!isBLWriteMethod(h.Action) && h.Action != "DeliverGoods") {
		return nil, bad
	}
	switch h.OperatorRole {
	case RoleExporter:
		if h.OperatorID != b.ExporterID {
			return nil, bad
		}
	case RoleImporter:
		if h.OperatorID != b.ImporterID {
			return nil, bad
		}
	case RoleCarrier:
		if h.OperatorID != b.CarrierID {
			return nil, bad
		}
	case RoleBank:
		if h.OperatorID != b.BankID {
			return nil, bad
		}
	default:
		return nil, bad
	}
	if n == 1 {
		if h.Action != "CreateBLDraft" || h.Timestamp != b.CreatedAt || h.OldStatus != "" || h.NewStatus != BLStatusDraft || h.OldDataHash != "" || h.NewVersion != 0 || h.OldVersion != 0 || h.OldHolderID != "" || h.NewHolderID != "" || h.OldConfirmationStatus != "" || h.NewConfirmationStatus != "" || h.OperatorRole != RoleCarrier {
			return nil, bad
		}
	} else {
		var p BLHistory
		ok, e = readJSONState(KeyBLHistory, versionField(b.BLID, n-1), &p)
		if e != nil {
			return nil, e
		}
		if !ok || p.BLID != b.BLID || p.OrderID != b.OrderID || p.Revision != n-1 || p.Timestamp > h.Timestamp || p.NewVersion != h.OldVersion || p.NewStatus != h.OldStatus || p.NewConfirmationStatus != h.OldConfirmationStatus || p.NewHolderID != h.OldHolderID || p.NewDataHash != h.OldDataHash {
			return nil, bad
		}
	}
	if !allowSecond && (h.Action == "DeliverGoods" || h.SurrenderID != "" || (h.TransferID != "" && h.OldHolderID != b.ExporterID)) {
		return nil, bad
	}
	if h.Action == "DeliverGoods" {
		v, e := loadBLVersion(b, h.NewVersion)
		if e != nil {
			return nil, e
		}
		if e = checkBLDeliveryHistory(b, v, &h); e != nil {
			return nil, e
		}
		return &h, nil
	}
	rec, exists, e := loadRequestRecord(h.OperatorID, h.RequestID)
	if e != nil {
		return nil, e
	}
	var receipt BLOperationResult
	if !exists || rec.Method != h.Action || rec.OrderID != b.OrderID || rec.TxID != h.TxID || rec.CreatedAt != h.Timestamp || validatePDFHash(rec.PayloadHash) != nil || json.Unmarshal([]byte(rec.Result), &receipt) != nil || !validBLReplay(h.Action, &receipt) || receipt.OrderID != b.OrderID || receipt.BLID != b.BLID || receipt.ContractVersion != b.ContractVersion || receipt.RequestID != h.RequestID || receipt.TxID != h.TxID || receipt.Revision != n || receipt.Version != h.NewVersion || receipt.Status != h.NewStatus || receipt.ConfirmationStatus != h.NewConfirmationStatus || receipt.HolderID != h.NewHolderID || receipt.AmendmentID != h.AmendmentID || receipt.TransferID != h.TransferID || receipt.SurrenderID != h.SurrenderID {
		return nil, bad
	}
	if h.NewVersion > 0 && (receipt.LCID != b.LCID || receipt.LCVersion != b.LCVersion || receipt.DocumentID != b.DocumentID) {
		return nil, bad
	}
	if !validBLHistoryActor(b, &h, &receipt) {
		return nil, bad
	}
	if h.TransferID != "" {
		a, err := loadBLTransferRecord(b, h.TransferID)
		if err != nil {
			return nil, blLinkedError(err)
		}
		if !allowSecond && a.TransferNo != 1 {
			return nil, bad
		}
		v, err := loadBLVersion(b, a.BLVersion)
		if err != nil {
			return nil, blLinkedError(err)
		}
		if err = validateBLTransferSettlement(b, v, a); err != nil {
			return nil, err
		}
		want := a.TransferNo - 1
		if h.Action == "AcceptBLTransfer" {
			want++
		}
		if receipt.TransferCount != want || a.FromHolderID != h.OldHolderID || a.BLVersion != h.OldVersion || a.BLVersionHash != h.OldDataHash {
			return nil, bad
		}
		if h.Action == "ProposeBLTransfer" {
			if a.AppliedAt != h.Timestamp || a.ApplyReason != h.Reason {
				return nil, bad
			}
		} else {
			if a.UpdatedAt != h.Timestamp || a.Status != h.NewApplicationStatus {
				return nil, bad
			}
			switch h.Action {
			case "AcceptBLTransfer", "RejectBLTransfer":
				if a.ReviewedAt != h.Timestamp || a.ReviewerID != h.OperatorID || a.ReviewReason != h.Reason {
					return nil, bad
				}
			case "WithdrawBLTransfer":
				if a.WithdrawnAt != h.Timestamp || a.WithdrawReason != h.Reason {
					return nil, bad
				}
			default:
				return nil, bad
			}
		}
	}

	if h.NewApplicationStatus != receipt.AmendmentStatus+receipt.TransferStatus+receipt.SurrenderStatus {
		return nil, bad
	}
	if n == b.Revision && (h.NewStatus != b.Status || h.NewVersion != b.Version || h.NewHolderID != b.HolderID || h.NewConfirmationStatus != b.ConfirmationStatus || h.Timestamp != b.UpdatedAt) {
		return nil, bad
	}
	for _, x := range []struct {
		n    int64
		hash string
	}{{h.OldVersion, h.OldDataHash}, {h.NewVersion, h.NewDataHash}} {
		if x.n > 0 {
			v, e := loadBLVersion(b, x.n)
			if e != nil {
				return nil, blLinkedError(e)
			}
			if v.DataHash != x.hash {
				return nil, bad
			}
		}
	}
	return &h, nil
}

// 校验提单历史操作人的角色及持有人
func validBLHistoryActor(b *BillOfLading, h *BLHistory, r *BLOperationResult) bool {
	if h.Action == "DeliverGoods" {
		return h.OperatorRole == RoleCarrier && h.OperatorID == b.CarrierID && h.OldStatus == BLStatusSurrendered && h.NewStatus == BLStatusDelivered && h.OldHolderID == "" && h.NewHolderID == ""
	}
	if h.OldVersion == 0 && h.Revision > 1 && validatePDFHash(h.OldDataHash) != nil {
		return false
	}
	if h.Action != "ApproveBLAmendment" && h.Action != "IssueBL" && h.OldVersion != h.NewVersion {
		return false
	}
	if h.Action == "ApproveBLAmendment" && h.NewVersion-1 != h.OldVersion {
		return false
	}
	if h.OldVersion > 0 {
		if h.OldStatus != BLStatusIssued || (h.Action != "ApproveBLAmendment" && h.OldDataHash != h.NewDataHash) {
			return false
		}
		if h.Action != "AcceptBLTransfer" && h.Action != "ApproveBLSurrender" && h.OldHolderID != h.NewHolderID {
			return false
		}
		if h.Action != "AcceptBL" && h.Action != "ObjectBL" && h.Action != "ApproveBLAmendment" && h.OldConfirmationStatus != h.NewConfirmationStatus {
			return false
		}
	}
	if h.NewVersion > 0 && h.Action != "ApproveBLSurrender" {
		holder := b.ExporterID
		if r.TransferCount == 1 {
			holder = b.BankID
		} else if r.TransferCount == 2 {
			holder = b.ImporterID
		}
		if h.NewHolderID != holder {
			return false
		}
	}
	if h.NewVersion > 0 && h.OldVersion == 0 && h.Action != "IssueBL" {
		return false
	}
	switch h.Action {
	case "CreateBLDraft":
		return h.Revision == 1 && h.OperatorRole == RoleCarrier && h.Reason == ""
	case "UpdateBLDraft", "WithdrawBLDraft":
		if h.OperatorRole != RoleCarrier || h.OldStatus != BLStatusDraft || h.OldVersion != 0 || h.OldHolderID != "" || h.OldConfirmationStatus != "" {
			return false
		}
		if h.Action == "UpdateBLDraft" {
			return h.Reason == "" && h.OldDataHash != h.NewDataHash
		}
		return validateReason(h.Reason, true) == nil && h.OldDataHash == h.NewDataHash
	case "IssueBL":
		return h.OperatorRole == RoleCarrier && h.OldStatus == BLStatusDraft && h.OldVersion == 0 && h.OldHolderID == "" && h.OldConfirmationStatus == "" && h.Reason == ""
	case "AcceptBL":
		return h.OperatorRole == RoleExporter && (h.OldConfirmationStatus == BLConfirmationPending || h.OldConfirmationStatus == BLConfirmationObjected)
	case "ObjectBL":
		return h.OperatorRole == RoleExporter && h.OldConfirmationStatus == BLConfirmationPending && validateReason(h.Reason, true) == nil
	case "ProposeBLAmendment":
		return h.OperatorRole == RoleCarrier && validateReason(h.Reason, true) == nil && h.OldApplicationStatus == ""
	case "ApproveBLAmendment", "RejectBLAmendment":
		return h.OperatorRole == RoleExporter && h.OldApplicationStatus == BLAmendmentPending && validateReason(h.Reason, h.Action == "RejectBLAmendment") == nil
	case "ProposeBLTransfer", "WithdrawBLTransfer":
		return h.OperatorID == h.OldHolderID && (h.OperatorRole == RoleExporter || h.OperatorRole == RoleBank) && validateReason(h.Reason, h.Action == "WithdrawBLTransfer") == nil
	case "AcceptBLTransfer", "RejectBLTransfer":
		if h.OldApplicationStatus != BLTransferPending || validateReason(h.Reason, h.Action == "RejectBLTransfer") != nil {
			return false
		}
		return (h.OldHolderID == b.ExporterID && h.OperatorRole == RoleBank) || (h.OldHolderID == b.BankID && h.OperatorRole == RoleImporter)
	case "RequestBLSurrender", "WithdrawBLSurrender":
		return h.OperatorRole == RoleImporter && h.OldHolderID == b.ImporterID && validateReason(h.Reason, h.Action == "WithdrawBLSurrender") == nil
	case "ApproveBLSurrender", "RejectBLSurrender":
		return h.OperatorRole == RoleCarrier && h.OldHolderID == b.ImporterID && h.OldApplicationStatus == BLSurrenderPending && validateReason(h.Reason, h.Action == "RejectBLSurrender") == nil
	}
	return false
}

// 分页查询未签发的提单草稿
func listBLDrafts(o *TradeOrder, cursor string, limit int64) (interface{}, error) {
	if cursor != "" && validateID(cursor) != nil {
		return nil, errors.New(ErrInvalidArgument)
	}
	prefix := o.OrderID + ":"
	it, e := newLogicalIterator(KeyOrderBLIndex, prefix+cursor, o.OrderID+";")
	if e != nil {
		return nil, errors.New(ErrStateRead)
	}
	items := make([]*BLDetailResult, 0)
	next := ""
	more := false
	var failure error
	for it.HasNext() {
		k, f, raw, e := it.Next()
		if e != nil {
			failure = logicalIteratorReadError(e)
			break
		}
		id := strings.TrimPrefix(f, prefix)
		var stored string
		if k != KeyOrderBLIndex || !strings.HasPrefix(f, prefix) || validateID(id) != nil || json.Unmarshal(raw, &stored) != nil || stored != id {
			failure = errors.New(ErrStateCorrupted)
			break
		}
		if id <= cursor {
			continue
		}
		b, e := loadBL(id)
		if e != nil {
			failure = blLinkedError(e)
			break
		}
		if b.OrderID != o.OrderID {
			failure = errors.New(ErrStateCorrupted)
			break
		}
		d, _, e := queryBLDetail(o, b)
		if e != nil {
			failure = blLinkedError(e)
			break
		}
		if b.Version > 0 {
			continue
		}
		if int64(len(items)) == limit {
			more = true
			break
		}
		items = append(items, d)
		next = id
	}
	closed, e := it.Close()
	if failure != nil {
		return nil, failure
	}
	if e != nil || !closed {
		return nil, errors.New(ErrStateRead)
	}
	if !more {
		next = ""
	}
	return map[string]interface{}{"items": items, "has_more": more, "next_cursor": next}, nil
}
func (c *CrossBorderTradeContract) queryBL(m string) protogo.Response {
	r, e := executeBLQuery(m)
	if e != nil {
		return sdk.Error(e.Error())
	}
	return documentQueryResponse(r)
}
func executeBLQuery(m string) (interface{}, error) {
	var q BLQueryRequest
	if e := decodeRequest(&q); e != nil {
		return nil, e
	}
	o, e := authorizeBLQuery(q.OrderID)
	if e != nil {
		return nil, e
	}
	limit, e := normalizeQueryLimit(q.Limit)
	if e != nil {
		return nil, e
	}
	if m == "ListBLDrafts" {
		return listBLDrafts(o, q.Cursor, limit)
	}
	var b *BillOfLading
	if m == "GetBLByOrder" {
		c, e := loadOrderBLContext(o)
		if e != nil {
			return nil, e
		}
		b = c.BL
	} else {
		if validateID(q.BLID) != nil {
			return nil, errors.New(ErrInvalidArgument)
		}
		b, e = loadBL(q.BLID)
		if e != nil {
			return nil, e
		}
	}
	d, c, e := queryBLDetail(o, b)
	if e != nil {
		return nil, e
	}
	switch m {
	case "GetBL", "GetBLByOrder":
		return d, nil
	case "GetBLHistory":
		if b.Revision == math.MaxInt64 || q.StartRevision < 0 || q.StartRevision > b.Revision+1 {
			return nil, errors.New(ErrInvalidArgument)
		}
		if e = auditBLHistory(o, b, c); e != nil {
			return nil, e
		}
		return lcNumberPage(q.StartRevision, b.Revision, limit, "revision", func(n int64) (interface{}, error) { return queryBLHistoryRecord(b, n) })
	case "ListBLVersions":
		return lcNumberPage(q.StartVersion, b.Version, limit, "version", func(n int64) (interface{}, error) { return queryBLVersion(o, c, n) })
	case "GetBLVersion", "VerifyBLFileHash", "VerifyBLVersionHash":
		v, e := queryBLVersion(o, c, q.Version)
		if e != nil {
			return nil, e
		}
		if m == "GetBLVersion" {
			return map[string]interface{}{"version": v, "is_effective": v.Version == b.Version}, nil
		}
		hash, stored := q.FileHash, v.FileHash
		if m == "VerifyBLVersionHash" {
			hash, stored = q.DataHash, v.DataHash
		}
		hash = strings.ToLower(hash)
		if e = validatePDFHash(hash); e != nil {
			return nil, e
		}
		return map[string]interface{}{"bl_id": b.BLID, "version": v.Version, "stored_hash": stored, "provided_hash": hash, "matched": hash == stored, "is_effective": v.Version == b.Version}, nil
	}
	if c == nil {
		return nil, errors.New(ErrInvalidBLStatus)
	}
	var key, id string
	var read func(string) (interface{}, error)
	switch m {
	case "GetBLAmendment", "ListBLAmendments":
		key, id = KeyBLAmendmentIndex, q.AmendmentID
		read = func(id string) (interface{}, error) { return loadBLAmendment(b, id) }
	case "GetBLTransfer", "ListBLTransfers":
		key, id = KeyBLTransferIndex, q.TransferID
		read = func(id string) (interface{}, error) { return loadBLTransfer(b, id) }
	case "GetBLSurrender", "ListBLSurrenders":
		key, id = KeyBLSurrenderIndex, q.SurrenderID
		read = func(id string) (interface{}, error) { return loadBLSurrender(b, id) }
	default:
		return nil, errors.New(ErrInvalidMethod)
	}
	if strings.HasPrefix(m, "List") {
		return lcIndexPage(key, b.BLID, q.Cursor, limit, func(id string) (interface{}, error) { v, e := read(id); return v, blLinkedError(e) })
	}
	if validateID(id) != nil {
		return nil, errors.New(ErrInvalidArgument)
	}
	return read(id)
}
