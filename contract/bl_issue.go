package main

import (
	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
	"encoding/json"
	"errors"
	"math"
	"reflect"
)

func (c *CrossBorderTradeContract) blIssue(m string) protogo.Response {
	b, e := executeBLIssue(m)
	if e != nil {
		return sdk.Error(e.Error())
	}
	return sdk.Success(b)
}
func executeBLIssue(m string) ([]byte, error) {
	var base BLRequestBase
	var rev, cv, orev, lrev int64
	var t BLTransportInput
	var f DocumentFile
	var reason, doc string
	var payload interface{}
	switch m {
	case "CreateBLDraft":
		var r CreateBLDraftRequest
		if e := decodeRequest(&r); e != nil {
			return nil, e
		}
		base = r.BLRequestBase
		cv = r.ContractVersion
		t = r.BLTransportInput
		f = r.DocumentFile
		payload = r
	case "UpdateBLDraft":
		var r UpdateBLDraftRequest
		if e := decodeRequest(&r); e != nil {
			return nil, e
		}
		base = r.BLRequestBase
		rev = r.ExpectedRevision
		t = r.BLTransportInput
		f = r.DocumentFile
		payload = r
	case "WithdrawBLDraft":
		var r WithdrawBLDraftRequest
		if e := decodeRequest(&r); e != nil {
			return nil, e
		}
		base = r.BLRequestBase
		rev = r.ExpectedRevision
		reason = r.Reason
		payload = r
	case "IssueBL":
		var r IssueBLRequest
		if e := decodeRequest(&r); e != nil {
			return nil, e
		}
		base = r.BLRequestBase
		rev = r.ExpectedRevision
		orev = r.ExpectedOrderRevision
		lrev = r.ExpectedLCRevision
		doc = r.DocumentID
		payload = r
	default:
		return nil, errors.New(ErrInvalidMethod)
	}
	if validateID(base.BLID) != nil || validateID(base.OrderID) != nil {
		return nil, errors.New(ErrInvalidArgument)
	}
	caller, e := getCallerIdentity()
	if e != nil {
		return nil, e
	}
	o, e := loadOrder(base.OrderID)
	if e != nil {
		return nil, e
	}
	if e = requireOrderCarrier(caller, o); e != nil {
		return nil, e
	}
	ctx, e := newIdempotencyContext(caller, base.RequestID, m, base.OrderID, payload)
	if e != nil {
		return nil, e
	}
	if data, replay, e := checkIdempotency(ctx); e != nil {
		return nil, e
	} else if replay {
		var result BLOperationResult
		if json.Unmarshal(data, &result) != nil || result.BLID != base.BLID || (m == "CreateBLDraft" && result.ContractVersion != cv) || (m == "IssueBL" && (result.DocumentID != doc || result.HolderID != o.ExporterID)) || (m != "CreateBLDraft" && (rev == math.MaxInt64 || result.Revision != rev+1)) {
			return nil, errors.New(ErrStateCorrupted)
		}
		return data, nil
	}
	if e = requireOrderStatus(o, OrderStatusConfirmed); e != nil {
		return nil, e
	}
	if e = validateCurrentOrderVersion(o); e != nil {
		return nil, e
	}
	_, exists, e := lcIndex(KeyOrderBLUnique, o.OrderID)
	if e != nil {
		return nil, e
	}
	if exists != o.BLIssued {
		return nil, errors.New(ErrStateCorrupted)
	}
	if exists {
		return nil, errors.New(ErrBLAlreadyIssued)
	}
	tx, e := getTransactionInfo()
	if e != nil {
		return nil, e
	}
	if tx.Timestamp < o.UpdatedAt {
		return nil, errors.New(ErrStateCorrupted)
	}
	cf := versionField(o.OrderID, o.Version)
	var b *BillOfLading
	var d *BLDraftData
	var old BillOfLading
	var oldHash, newHash string
	if m == "CreateBLDraft" {
		if e = checkVersion(o, cv); e != nil {
			return nil, e
		}
		if e = blAbsent(KeyBL, base.BLID, ErrBLAlreadyExists); e != nil {
			return nil, e
		}
		existingBLs, scanErr := readTradeIndexRange(KeyOrderBLIndex, o.OrderID+":", o.OrderID+";")
		if scanErr != nil {
			return nil, scanErr
		}
		for _, existingID := range existingBLs {
			existing, loadErr := loadBL(existingID)
			if loadErr != nil {
				return nil, loadErr
			}
			if existing.OrderID != o.OrderID {
				return nil, errors.New(ErrStateCorrupted)
			}
			if existing.ContractVersion == cv && existing.Status == BLStatusDraft && existing.Version == 0 {
				if !validBLDraftMaster(existing, o) {
					return nil, errors.New(ErrStateCorrupted)
				}
				if _, loadErr = checkedBLDraft(existing, o); loadErr != nil {
					return nil, loadErr
				}
				return nil, errors.New(ErrPendingBLDraft)
			}
		}
		if id, found, err := lcIndex(KeyContractPendingBLDraft, cf); err != nil {
			return nil, err
		} else if found {
			pending, err := loadBL(id)
			if err != nil {
				if err.Error() == ErrBLNotFound {
					return nil, errors.New(ErrStateCorrupted)
				}
				return nil, err
			}
			if pending.OrderID != o.OrderID || pending.ContractVersion != cv || !validBLDraftMaster(pending, o) {
				return nil, errors.New(ErrStateCorrupted)
			}
			if err = blRequireIndex(KeyOrderBLIndex, o.OrderID+":"+id, id); err != nil {
				return nil, err
			}
			if _, err = checkedBLDraft(pending, o); err != nil {
				return nil, err
			}
			return nil, errors.New(ErrPendingBLDraft)
		}
		for _, x := range [][2]string{{KeyBLDraft, base.BLID}, {KeyOrderBLIndex, o.OrderID + ":" + base.BLID}, {KeyBLVersion, versionField(base.BLID, 1)}, {KeyBLHistory, versionField(base.BLID, 1)}} {
			if e = blAbsent(x[0], x[1], ErrStateCorrupted); e != nil {
				return nil, e
			}
		}
		b = &BillOfLading{BLID: base.BLID, OrderID: o.OrderID, ContractVersion: cv, ExporterID: o.ExporterID, ImporterID: o.ImporterID, CarrierID: o.CarrierID, BankID: o.BankID, Status: BLStatusDraft, Revision: 1, CreatedAt: tx.Timestamp, UpdatedAt: tx.Timestamp}
		d = &BLDraftData{BLID: b.BLID, OrderID: b.OrderID, ContractVersion: cv, CreatedAt: tx.Timestamp, UpdatedAt: tx.Timestamp}
	} else {
		b, e = loadBL(base.BLID)
		if e != nil {
			return nil, e
		}
		if b.OrderID != o.OrderID || b.CarrierID != caller.IdentityID {
			return nil, errors.New(ErrPermissionDenied)
		}
		if b.ContractVersion != o.Version || b.Status != BLStatusDraft || b.Version != 0 {
			return nil, errors.New(ErrInvalidBLStatus)
		}
		if !validBLDraftMaster(b, o) || b.Revision == math.MaxInt64 || tx.Timestamp < b.UpdatedAt {
			return nil, errors.New(ErrStateCorrupted)
		}
		if rev != b.Revision {
			return nil, errors.New(ErrRevisionConflict)
		}
		if e = blRequireIndex(KeyContractPendingBLDraft, cf, b.BLID); e != nil {
			return nil, e
		}
		if e = blRequireIndex(KeyOrderBLIndex, o.OrderID+":"+b.BLID, b.BLID); e != nil {
			return nil, e
		}
		d, e = checkedBLDraft(b, o)
		if e != nil {
			return nil, e
		}
		old = *b
		oldHash, e = blDraftHash(d)
		if e != nil {
			return nil, e
		}
		if e = blAbsent(KeyBLHistory, versionField(b.BLID, b.Revision+1), ErrStateCorrupted); e != nil {
			return nil, e
		}
		b.Revision++
		b.UpdatedAt = tx.Timestamp
	}
	if m == "CreateBLDraft" || m == "UpdateBLDraft" {
		if e = normalizeBLTransport(&t, o, tx.Timestamp); e != nil {
			return nil, e
		}
		if e = normalizeBLFile(&f); e != nil {
			return nil, e
		}
		data := BLBusinessData{GoodsName: o.GoodsName, GoodsDesc: o.GoodsDesc, Quantity: o.Quantity, QuantityUnit: o.QuantityUnit, BLTransportInput: t}
		if m == "UpdateBLDraft" && reflect.DeepEqual(data, d.BLBusinessData) && f.FileHash == d.FileHash {
			return nil, errors.New(ErrBLDataUnchanged)
		}
		d.BLBusinessData = data
		d.DocumentFile = f
		d.UpdatedAt = tx.Timestamp
	}
	newHash, e = blDraftHash(d)
	if e != nil {
		return nil, e
	}
	if m == "WithdrawBLDraft" {
		if e = validateReason(reason, true); e != nil {
			return nil, e
		}
		b.Status = BLStatusWithdrawn
		b.WithdrawnAt = tx.Timestamp
	}
	if m == "IssueBL" {
		if validateID(doc) != nil {
			return nil, errors.New(ErrInvalidArgument)
		}
		if e = checkRevision(o, orev); e != nil {
			return nil, e
		}
		if o.Revision == math.MaxInt64 {
			return nil, errors.New(ErrStateCorrupted)
		}
		if e = ensureNoPendingApplication(o.OrderID); e != nil {
			return nil, e
		}
		if e = validateOrderHistoryAppend(o.OrderID, o.Revision); e != nil {
			return nil, e
		}
		if e = requireLCForBillOfLading(o, tx.Timestamp); e != nil {
			return nil, e
		}
		l, v, e := loadOrderLCContext(o)
		if e != nil {
			return nil, e
		}
		if l.Revision != lrev {
			return nil, errors.New(ErrRevisionConflict)
		}
		if d.OnBoardDate > v.LatestShipmentAt {
			return nil, errors.New(ErrBLShipmentDeadlineExceeded)
		}
		if e = blAbsent(KeyDocument, doc, ErrDocumentExists); e != nil {
			return nil, e
		}
		if e = blAbsent(KeyBLDocumentUnique, doc, ErrDocumentExists); e != nil {
			return nil, e
		}
		for _, x := range [][2]string{{KeyBLVersion, versionField(b.BLID, 1)}, {KeyDocumentVersion, versionField(doc, 1)}, {KeyDocumentHistory, versionField(doc, 1)}, {KeyOrderDocumentIndex, o.OrderID + ":" + doc}, {KeyContractDocumentIndex, cf + ":" + doc}} {
			if e = blAbsent(x[0], x[1], ErrStateCorrupted); e != nil {
				return nil, e
			}
		}
		b.Status = BLStatusIssued
		b.ConfirmationStatus = BLConfirmationPending
		b.HolderID = o.ExporterID
		b.Version = 1
		b.IssuedAt = tx.Timestamp
		b.LCID = l.LCID
		b.LCVersion = v.Version
		b.LCBasisHash = v.DataHash
		b.DocumentID = doc
		bv := BLVersion{BLID: b.BLID, OrderID: b.OrderID, ContractVersion: b.ContractVersion, Version: 1, ExporterID: b.ExporterID, ImporterID: b.ImporterID, CarrierID: b.CarrierID, BankID: b.BankID, LCID: b.LCID, LCVersion: b.LCVersion, LCBasisHash: b.LCBasisHash, DocumentID: doc, DocumentVersion: 1, BLBusinessData: d.BLBusinessData, DocumentFile: d.DocumentFile, IssuedAt: tx.Timestamp, CreatedAt: tx.Timestamp, OperatorID: caller.IdentityID, Operation: OperationIssueBL, TxID: tx.TxID}
		bv.DataHash, e = blVersionHash(bv)
		if e != nil {
			return nil, e
		}
		newHash = bv.DataHash
		if e = createJSONState(KeyBLVersion, versionField(b.BLID, 1), &bv); e != nil {
			return nil, e
		}
		if e = createBLDocument(b, &bv, ctx, tx); e != nil {
			return nil, e
		}
		if e = createJSONState(KeyOrderBLUnique, o.OrderID, b.BLID); e != nil {
			return nil, e
		}
		o.BLIssued = true
		o.Revision++
		o.UpdatedAt = tx.Timestamp
		if e = saveOrder(o); e != nil {
			return nil, e
		}
		if e = appendOrderHistory(&OrderHistory{OrderID: o.OrderID, Operation: OperationIssueBL, OperatorID: caller.IdentityID, OperatorOrg: caller.OrgID, OldStatus: o.Status, NewStatus: o.Status, OldVersion: o.Version, NewVersion: o.Version, OldRevision: o.Revision - 1, NewRevision: o.Revision, RelatedID: b.BLID, RequestID: ctx.RequestID, Timestamp: tx.Timestamp, TxID: tx.TxID}); e != nil {
			return nil, e
		}
	}
	if m == "CreateBLDraft" {
		for _, x := range []struct {
			k, f string
			v    interface{}
		}{{KeyBL, b.BLID, b}, {KeyBLDraft, b.BLID, d}, {KeyOrderBLIndex, o.OrderID + ":" + b.BLID, b.BLID}, {KeyContractPendingBLDraft, cf, b.BLID}} {
			if e = createJSONState(x.k, x.f, x.v); e != nil {
				return nil, e
			}
		}
	} else {
		if e = writeJSONState(KeyBL, b.BLID, b); e != nil {
			return nil, e
		}
		if m == "UpdateBLDraft" {
			if e = writeJSONState(KeyBLDraft, b.BLID, d); e != nil {
				return nil, e
			}
		} else {
			if e = deleteState(KeyContractPendingBLDraft, cf); e != nil {
				return nil, e
			}
		}
	}
	h := BLHistory{BLID: b.BLID, OrderID: b.OrderID, Revision: b.Revision, Action: m, OldVersion: old.Version, NewVersion: b.Version, OldStatus: old.Status, NewStatus: b.Status, OldConfirmationStatus: old.ConfirmationStatus, NewConfirmationStatus: b.ConfirmationStatus, OldHolderID: old.HolderID, NewHolderID: b.HolderID, OldDataHash: oldHash, NewDataHash: newHash, OperatorID: caller.IdentityID, OperatorRole: caller.Role, Reason: reason, RequestID: ctx.RequestID, TxID: tx.TxID, Timestamp: tx.Timestamp}
	if e = createJSONState(KeyBLHistory, versionField(b.BLID, b.Revision), &h); e != nil {
		return nil, e
	}
	return saveBLResult(ctx, b, o, tx)
}
