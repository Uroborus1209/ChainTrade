package main

import (
	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
	"encoding/json"
	"errors"
)

func (c *CrossBorderTradeContract) customsWrite(m string) protogo.Response {
	r, e := executeCustomsWrite(m)
	if e != nil {
		return sdk.Error(e.Error())
	}
	return sdk.Success(r)
}
func executeCustomsWrite(m string) ([]byte, error) {
	var q CreateCustomsApplicationRequest
	var u UpdateCustomsApplicationDraftRequest
	var s CustomsApplicationRequest
	var w CustomsReviewRequest
	var p ApproveCustomsApplicationRequest
	var base TradeRequestBase
	var id, reason string
	var expected int64
	var payload interface{}
	switch m {
	case "CreateCustomsApplication":
		if e := decodeRequest(&q); e != nil {
			return nil, e
		}
		base = q.TradeRequestBase
		id = q.ApplicationID
		reason = q.Reason
		payload = &q
	case "UpdateCustomsApplicationDraft":
		if e := decodeRequest(&u); e != nil {
			return nil, e
		}
		base = u.TradeRequestBase
		id = u.ApplicationID
		expected = u.ExpectedRevision
		payload = &u
	case "SubmitCustomsApplication":
		if e := decodeRequest(&s); e != nil {
			return nil, e
		}
		base = s.TradeRequestBase
		id = s.ApplicationID
		expected = s.ExpectedRevision
		payload = &s
	case "WithdrawCustomsApplication", "RejectCustomsApplication":
		if e := decodeRequest(&w); e != nil {
			return nil, e
		}
		base = w.TradeRequestBase
		id = w.ApplicationID
		expected = w.ExpectedRevision
		reason = w.Reason
		payload = &w
	case "ApproveCustomsApplication":
		if e := decodeRequest(&p); e != nil {
			return nil, e
		}
		base = p.TradeRequestBase
		id = p.ApplicationID
		expected = p.ExpectedRevision
		reason = p.Reason
		payload = &p
	default:
		return nil, errors.New(ErrInvalidMethod)
	}
	if validateID(id) != nil || validateReason(reason, m == "WithdrawCustomsApplication" || m == "RejectCustomsApplication") != nil {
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
	create := m == "CreateCustomsApplication"
	review := m == "ApproveCustomsApplication" || m == "RejectCustomsApplication"
	var a *CustomsApplication
	if review {
		if e = requireTradeRegulatoryAccess(caller, o, ScopeCustomsReview); e != nil {
			return nil, e
		}
		a, e = loadCustomsApplication(o, id)
		if e != nil {
			return nil, e
		}
		if a.CustomsID != caller.IdentityID {
			return nil, errors.New(ErrPermissionDenied)
		}
	} else {
		if e = requireOrderImporter(caller, o); e != nil {
			return nil, e
		}
		if !create {
			a, e = loadCustomsApplication(o, id)
			if e != nil {
				return nil, e
			}
		}
	}
	ctx, e := newIdempotencyContext(caller, base.RequestID, m, base.OrderID, payload)
	if e != nil {
		return nil, e
	}
	data, yes, e := checkIdempotency(ctx)
	if e != nil {
		return nil, e
	}
	if yes {
		var r TradeOperationResult
		if json.Unmarshal(data, &r) != nil || r.ApplicationID != id || (!create && r.ApplicationRevision != expected+1) {
			return nil, tradeCorrupted()
		}
		a, e = loadCustomsApplication(o, id)
		if e != nil {
			return nil, tradeSpecializedLinked(e)
		}
		if r.EntityID != a.DeclarationID || r.ContractVersion != a.ContractVersion || (create && (a.DeclarationID != q.DeclarationID || a.ContractVersion != q.ContractVersion || a.CustomsID != q.CustomsID)) || (m == "ApproveCustomsApplication" && (r.DocumentID != p.DocumentID || r.Version != a.ApprovedVersion || a.Status != TradeApplicationApproved)) {
			return nil, tradeCorrupted()
		}
		var h TradeEntityHistory
		ok, e := readJSONState(KeyCustomsAppHistory, versionField(id, r.ApplicationRevision), &h)
		if e != nil {
			return nil, e
		}
		if !ok || h.RequestID != base.RequestID || h.TxID != r.TxID || h.Action != m || h.NewDataHash != r.ApplicationDataHash || h.NewStatus != r.ApplicationStatus || h.RelatedID != a.DeclarationID || h.OperatorID != caller.IdentityID || h.OperatorRole != caller.Role || h.Reason != reason {
			return nil, tradeCorrupted()
		}
		if _, e = checkTradeHistory(KeyCustomsAppHistory, "CUSTOMS_APPLICATION", id, o.OrderID, a.ContractVersion, r.ApplicationRevision, r.ApplicationStatus, r.ApplicationDataHash, h.Timestamp); e != nil {
			return nil, e
		}
		if _, e = checkTradeHistoryPredecessor(KeyCustomsAppHistory, &h); e != nil {
			return nil, e
		}
		if m == "ApproveCustomsApplication" {
			master, e := loadCustomsMaster(o, a.ContractVersion)
			if e != nil {
				return nil, tradeSpecializedLinked(e)
			}
			d, e := loadDocument(master.DocumentID)
			if e != nil {
				return nil, tradeSpecializedLinked(e)
			}
			if _, _, e = checkCustomsDocument(o, master, d); e != nil {
				return nil, e
			}
			if e = checkCustomsReleaseState(o, master); e != nil {
				return nil, e
			}
			ver, _, e := checkCustomsDocumentVersion(o, master, d, r.Version)
			if e != nil {
				return nil, e
			}
			if a.DocumentFile != ver.DocumentFile || ver.DataHash != r.EntityDataHash {
				return nil, tradeCorrupted()
			}
		}
		return data, nil
	}
	cv := o.Version
	if create {
		cv = q.ContractVersion
	} else {
		cv = a.ContractVersion
	}
	if e = tradeCurrent(o, cv); e != nil {
		return nil, e
	}
	snapshot, e := tradeContract(o, cv)
	if e != nil {
		return nil, e
	}
	tx, e := getTransactionInfo()
	if e != nil {
		return nil, e
	}
	if tx.Timestamp < o.UpdatedAt {
		return nil, errors.New(ErrInvalidArgument)
	}
	if e = ensureTradeContentUnlocked(o); e != nil {
		return nil, e
	}
	cf := versionField(o.OrderID, cv)
	c, old, e := loadOrderCustomsContext(o, cv)
	if e != nil && e.Error() != ErrCustomsNotFound {
		return nil, e
	}
	if e != nil {
		c = nil
		old = nil
	}
	var current int64
	if c != nil {
		current = c.Version
	}
	var oldStatus, oldHash string
	var oldVersion int64
	var reserve bool
	var issued *CustomsVersion
	if create {
		bc, bv, e := currentCustomsBasis(o, q.BLVersion)
		if e != nil {
			return nil, e
		}
		_ = bc
		f := q.DocumentFile
		if e = normalizeCustomsFile(&f); e != nil {
			return nil, e
		}
		if validateID(q.DeclarationID) != nil || validateID(q.CustomsID) != nil || !validCustomsInput(q.CustomsInput) || q.BaseVersion < 0 {
			return nil, errors.New(ErrInvalidArgument)
		}
		if q.BaseVersion != current {
			return nil, errors.New(ErrVersionConflict)
		}
		if e = blAbsent(KeyCustomsApplication, id, ErrCustomsApplicationExists); e != nil {
			return nil, e
		}
		applicationIDs, scanErr := readTradeIndexRange(KeyCustomsIndex, cf+":", versionField(o.OrderID, cv)+";")
		if scanErr != nil {
			return nil, scanErr
		}
		for _, existingID := range applicationIDs {
			var existing CustomsApplication
			ok, readErr := readJSONState(KeyCustomsApplication, existingID, &existing)
			if readErr != nil {
				return nil, readErr
			}
			if !ok || existing.ApplicationID != existingID || existing.OrderID != o.OrderID || existing.ContractVersion != cv || validateID(existing.DeclarationID) != nil {
				return nil, tradeCorrupted()
			}
			if existing.Status == TradeApplicationDraft || existing.Status == TradeApplicationPending {
				return nil, errors.New(ErrPendingCustomsApplication)
			}
		}
		if pid, ok, e := tradeIndex(KeyCustomsPending, cf); e != nil {
			return nil, e
		} else if ok {
			pending, pe := loadCustomsApplication(o, pid)
			if pe != nil {
				return nil, tradeSpecializedLinked(pe)
			}
			if pending.ContractVersion != cv || (pending.Status != TradeApplicationDraft && pending.Status != TradeApplicationPending) {
				return nil, tradeCorrupted()
			}
			return nil, errors.New(ErrPendingCustomsApplication)
		}
		rid, ok, e := tradeIndex(KeyCustomsContractReservation, cf)
		if e != nil {
			return nil, e
		}
		if ok {
			if rid != q.DeclarationID {
				return nil, errors.New(ErrDeclarationIDReserved)
			}
			if e = requireTradeIndexValue(KeyCustomsReservation, q.DeclarationID, cf); e != nil {
				return nil, e
			}
		} else {
			if c != nil {
				return nil, tradeCorrupted()
			}
			if e = blAbsent(KeyCustomsReservation, q.DeclarationID, ErrDeclarationIDReserved); e != nil {
				return nil, e
			}
			if e = blAbsent(KeyCustoms, q.DeclarationID, ErrDeclarationIDReserved); e != nil {
				return nil, e
			}
			reserve = true
		}
		if c != nil && c.DeclarationID != q.DeclarationID {
			return nil, errors.New(ErrDeclarationIDReserved)
		}
		target, e := loadIdentityByID(q.CustomsID)
		if e != nil {
			return nil, e
		}
		if e = requireTradeRegulatoryAccess(target, o, ScopeCustomsReview); e != nil {
			return nil, e
		}
		a = &CustomsApplication{ApplicationID: id, DeclarationID: q.DeclarationID, OrderID: o.OrderID, ContractVersion: cv, BaseVersion: q.BaseVersion, Revision: 1, ApplicantID: caller.IdentityID, CustomsID: q.CustomsID, CustomsBusinessData: customsData(snapshot.OrderData, bv, q.CustomsInput), DocumentFile: f, Status: TradeApplicationDraft, ApplyReason: reason, CreatedAt: tx.Timestamp, UpdatedAt: tx.Timestamp}
	} else {
		if a.BaseVersion != current || (c != nil && c.DeclarationID != a.DeclarationID) {
			return nil, errors.New(ErrVersionConflict)
		}
		if a.Revision != expected {
			return nil, errors.New(ErrRevisionConflict)
		}
		if tx.Timestamp < a.UpdatedAt {
			return nil, errors.New(ErrInvalidArgument)
		}
		if e = tradeNext(a.Revision); e != nil {
			return nil, e
		}
		oldStatus = a.Status
		oldHash, e = hashJSON(*a)
		if e != nil {
			return nil, e
		}
		oldVersion = a.ApprovedVersion
		switch m {
		case "UpdateCustomsApplicationDraft":
			if a.Status != TradeApplicationDraft {
				return nil, errors.New(ErrInvalidCustomsStatus)
			}
			if !validCustomsInput(u.CustomsInput) {
				return nil, errors.New(ErrInvalidArgument)
			}
			_, bv, e := currentCustomsBasis(o, u.BLVersion)
			if e != nil {
				return nil, e
			}
			f := u.DocumentFile
			if e = normalizeCustomsFile(&f); e != nil {
				return nil, e
			}
			next := customsData(snapshot.OrderData, bv, u.CustomsInput)
			if a.CustomsBusinessData == next && a.FileHash == f.FileHash {
				return nil, errors.New(ErrCustomsDataUnchanged)
			}
			a.CustomsBusinessData = next
			a.DocumentFile = f
		case "SubmitCustomsApplication":
			if a.Status != TradeApplicationDraft {
				return nil, errors.New(ErrInvalidCustomsStatus)
			}
			bc, _, e := currentCustomsBasis(o, a.BLRef.Version)
			if e != nil {
				return nil, e
			}
			if bc.BL.Revision != s.ExpectedBLRevision {
				return nil, errors.New(ErrRevisionConflict)
			}
			target, e := loadIdentityByID(a.CustomsID)
			if e != nil {
				return nil, e
			}
			if e = requireTradeRegulatoryAccess(target, o, ScopeCustomsReview); e != nil {
				return nil, e
			}
			a.Status = TradeApplicationPending
			a.SubmittedAt = tx.Timestamp
		case "WithdrawCustomsApplication":
			if a.Status != TradeApplicationDraft && a.Status != TradeApplicationPending {
				return nil, errors.New(ErrInvalidCustomsStatus)
			}
			a.Status = TradeApplicationWithdrawn
			a.WithdrawReason = reason
			a.WithdrawnAt = tx.Timestamp
		case "ApproveCustomsApplication", "RejectCustomsApplication":
			if a.Status != TradeApplicationPending {
				return nil, errors.New(ErrInvalidCustomsStatus)
			}
			auth, e := tradeAuthority(caller, o, ScopeCustomsReview, tx.Timestamp)
			if e != nil {
				return nil, e
			}
			a.ReviewerID = caller.IdentityID
			a.ReviewReason = reason
			a.ReviewedAt = tx.Timestamp
			a.Authority = auth
			if m == "RejectCustomsApplication" {
				a.Status = TradeApplicationRejected
				break
			}
			if p.ExpectedCustomsRevision != current {
				return nil, errors.New(ErrRevisionConflict)
			}
			if validateID(p.DocumentID) != nil {
				return nil, errors.New(ErrInvalidArgument)
			}
			bc, _, e := currentCustomsBasis(o, a.BLRef.Version)
			if e != nil {
				return nil, e
			}
			if bc.BL.Revision != p.ExpectedBLRevision {
				return nil, errors.New(ErrRevisionConflict)
			}
			f := a.DocumentFile
			if c == nil {
				if e = blAbsent(KeyCustoms, a.DeclarationID, ErrDeclarationIDReserved); e != nil {
					return nil, e
				}
				if e = blAbsent(KeyDocument, p.DocumentID, ErrDocumentExists); e != nil {
					return nil, e
				}
				if e = blAbsent(KeyCustomsDocumentUnique, p.DocumentID, ErrStateCorrupted); e != nil {
					return nil, e
				}
				if e = blAbsent(KeyOrderDocumentIndex, o.OrderID+":"+p.DocumentID, ErrStateCorrupted); e != nil {
					return nil, e
				}
				if e = blAbsent(KeyContractDocumentIndex, cf+":"+p.DocumentID, ErrStateCorrupted); e != nil {
					return nil, e
				}
				c = &CustomsDeclaration{DeclarationID: a.DeclarationID, OrderID: o.OrderID, ContractVersion: cv, ImporterID: o.ImporterID, DocumentID: p.DocumentID, Status: CustomsApproved, ApprovedAt: tx.Timestamp}
			} else {
				if e = tradeNext(c.Version); e != nil {
					return nil, e
				}
				if p.DocumentID != c.DocumentID {
					return nil, errors.New(ErrInvalidArgument)
				}
				if f.FileHash == old.FileHash {
					return nil, errors.New(ErrCustomsFileUnchanged)
				}
				if tx.Timestamp < c.UpdatedAt {
					return nil, errors.New(ErrInvalidArgument)
				}
			}
			c.Version++
			c.Revision = c.Version
			c.UpdatedAt = tx.Timestamp
			c.ApprovedAt = tx.Timestamp
			a.Status = TradeApplicationApproved
			a.ApprovedVersion = c.Version
			issued = &CustomsVersion{DeclarationID: c.DeclarationID, ApplicationID: id, OrderID: o.OrderID, ContractVersion: cv, Version: c.Version, ImporterID: o.ImporterID, ReviewerID: caller.IdentityID, Authority: auth, CustomsBusinessData: a.CustomsBusinessData, DocumentFile: f, DocumentID: c.DocumentID, DocumentVersion: c.Version, CreatedAt: tx.Timestamp, TxID: tx.TxID}
			issued.DataHash, e = customsVersionHash(*issued)
			if e != nil {
				return nil, e
			}
		}
		a.Revision++
		a.UpdatedAt = tx.Timestamp
	}
	hash, e := hashJSON(*a)
	if e != nil {
		return nil, e
	}
	if e = blAbsent(KeyCustomsAppHistory, versionField(id, a.Revision), ErrStateCorrupted); e != nil {
		return nil, e
	}
	if issued != nil {
		for _, x := range [][2]string{{KeyCustomsVersion, versionField(c.DeclarationID, c.Version)}, {KeyCustomsHistory, versionField(c.DeclarationID, c.Version)}, {KeyDocumentVersion, versionField(c.DocumentID, c.Version)}, {KeyDocumentHistory, versionField(c.DocumentID, c.Version)}} {
			if e = blAbsent(x[0], x[1], ErrStateCorrupted); e != nil {
				return nil, e
			}
		}
	}
	if create {
		if e = blAbsent(KeyCustomsIndex, cf+":"+id, ErrStateCorrupted); e != nil {
			return nil, e
		}
		if reserve {
			if e = createJSONState(KeyCustomsReservation, a.DeclarationID, cf); e != nil {
				return nil, e
			}
			if e = createJSONState(KeyCustomsContractReservation, cf, a.DeclarationID); e != nil {
				return nil, e
			}
		}
		if e = createJSONState(KeyCustomsApplication, id, a); e != nil {
			return nil, e
		}
		if e = createJSONState(KeyCustomsPending, cf, id); e != nil {
			return nil, e
		}
		if e = createJSONState(KeyCustomsIndex, cf+":"+id, id); e != nil {
			return nil, e
		}
	} else {
		if e = writeJSONState(KeyCustomsApplication, id, a); e != nil {
			return nil, e
		}
		if a.Status != TradeApplicationDraft && a.Status != TradeApplicationPending {
			if e = deleteState(KeyCustomsPending, cf); e != nil {
				return nil, e
			}
		}
	}
	if e = tradeHistory(KeyCustomsAppHistory, "CUSTOMS_APPLICATION", id, o, cv, a.Revision, oldVersion, a.ApprovedVersion, oldStatus, a.Status, oldHash, hash, a.DeclarationID, reason, caller, ctx, tx); e != nil {
		return nil, e
	}
	if issued != nil {
		if current == 0 {
			if e = createJSONState(KeyCustoms, c.DeclarationID, c); e != nil {
				return nil, e
			}
			if e = createJSONState(KeyCustomsUniqueContract, cf, c.DeclarationID); e != nil {
				return nil, e
			}
		} else {
			if e = writeJSONState(KeyCustoms, c.DeclarationID, c); e != nil {
				return nil, e
			}
		}
		if e = createJSONState(KeyCustomsVersion, versionField(c.DeclarationID, c.Version), issued); e != nil {
			return nil, e
		}
		var oh, os string
		if old != nil {
			oh = old.DataHash
			os = CustomsApproved
		}
		if e = tradeHistory(KeyCustomsHistory, "CUSTOMS", c.DeclarationID, o, cv, c.Revision, current, c.Version, os, c.Status, oh, issued.DataHash, id, reason, caller, ctx, tx); e != nil {
			return nil, e
		}
		if e = writeCustomsDocument(c, a, old, issued, ctx, tx); e != nil {
			return nil, e
		}
	}
	r := TradeOperationResult{OrderID: o.OrderID, ContractVersion: cv, EntityType: "CUSTOMS", EntityID: a.DeclarationID, ApplicationID: id, ApplicationStatus: a.Status, ApplicationRevision: a.Revision, ApplicationDataHash: hash, RequestID: ctx.RequestID, TxID: tx.TxID}
	if c != nil {
		r.Status = c.Status
		r.Version = c.Version
		r.Revision = c.Revision
		r.DocumentID = c.DocumentID
		if issued != nil {
			r.EntityDataHash = issued.DataHash
		} else {
			r.EntityDataHash = old.DataHash
		}
	}
	return saveTradeResult(r, ctx, tx)
}
