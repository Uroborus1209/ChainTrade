package main

import (
	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
	"encoding/json"
	"errors"
)

func (c *CrossBorderTradeContract) originWrite(m string) protogo.Response {
	r, e := executeOriginWrite(m)
	if e != nil {
		return sdk.Error(e.Error())
	}
	return sdk.Success(r)
}
func executeOriginWrite(m string) ([]byte, error) {
	var q CreateOriginApplicationRequest
	var u UpdateOriginApplicationDraftRequest
	var s OriginApplicationRequest
	var w OriginReviewRequest
	var p ApproveOriginApplicationRequest
	var base TradeRequestBase
	var id, reason string
	var expected int64
	var payload interface{}
	switch m {
	case "CreateOriginApplication":
		if e := decodeRequest(&q); e != nil {
			return nil, e
		}
		base = q.TradeRequestBase
		id = q.ApplicationID
		reason = q.Reason
		payload = &q
	case "UpdateOriginApplicationDraft":
		if e := decodeRequest(&u); e != nil {
			return nil, e
		}
		base = u.TradeRequestBase
		id = u.ApplicationID
		expected = u.ExpectedRevision
		payload = &u
	case "SubmitOriginApplication":
		if e := decodeRequest(&s); e != nil {
			return nil, e
		}
		base = s.TradeRequestBase
		id = s.ApplicationID
		expected = s.ExpectedRevision
		payload = &s
	case "WithdrawOriginApplication", "RejectOriginApplication":
		if e := decodeRequest(&w); e != nil {
			return nil, e
		}
		base = w.TradeRequestBase
		id = w.ApplicationID
		expected = w.ExpectedRevision
		reason = w.Reason
		payload = &w
	case "ApproveOriginApplication":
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
	if validateID(id) != nil || validateReason(reason, m == "WithdrawOriginApplication" || m == "RejectOriginApplication") != nil {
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
	create := m == "CreateOriginApplication"
	review := m == "ApproveOriginApplication" || m == "RejectOriginApplication"
	var a *OriginApplication
	if review {
		if e = requireTradeRegulatoryAccess(caller, o, ScopeOriginCertification); e != nil {
			return nil, e
		}
		a, e = loadOriginApplication(o, id)
		if e != nil {
			return nil, e
		}
		if a.InspectorID != caller.IdentityID {
			return nil, errors.New(ErrPermissionDenied)
		}
	} else {
		if e = requireOrderExporter(caller, o); e != nil {
			return nil, e
		}
		if !create {
			a, e = loadOriginApplication(o, id)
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
		a, e = loadOriginApplication(o, id)
		if e != nil {
			return nil, tradeSpecializedLinked(e)
		}
		if r.EntityID != a.OriginID || r.ContractVersion != a.ContractVersion || (create && (a.OriginID != q.OriginID || a.ContractVersion != q.ContractVersion || a.InspectorID != q.InspectorID)) || (m == "ApproveOriginApplication" && (r.DocumentID != p.DocumentID || r.Version != a.IssuedVersion || a.Status != TradeApplicationApproved)) {
			return nil, tradeCorrupted()
		}
		var h TradeEntityHistory
		ok, e := readJSONState(KeyOriginAppHistory, versionField(id, r.ApplicationRevision), &h)
		if e != nil {
			return nil, e
		}
		if !ok || h.RequestID != base.RequestID || h.TxID != r.TxID || h.Action != m || h.NewDataHash != r.ApplicationDataHash || h.NewStatus != r.ApplicationStatus {
			return nil, tradeCorrupted()
		}
		if m == "ApproveOriginApplication" {
			master, e := loadOriginMaster(o, a.ContractVersion)
			if e != nil {
				return nil, tradeSpecializedLinked(e)
			}
			ver, e := loadOriginVersion(o, master, r.Version)
			if e != nil {
				return nil, e
			}
			f := p.DocumentFile
			if normalizeOriginFile(&f) != nil || f != ver.DocumentFile || ver.DataHash != r.EntityDataHash {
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
	c, old, e := loadOrderOriginContext(o, cv)
	if e != nil && e.Error() != ErrOriginNotFound {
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
	var issued *OriginVersion
	if create {
		if validateID(q.OriginID) != nil || validateID(q.InspectorID) != nil || !validOriginInput(q.OriginInput) || q.BaseVersion < 0 {
			return nil, errors.New(ErrInvalidArgument)
		}
		if q.BaseVersion != current {
			return nil, errors.New(ErrVersionConflict)
		}
		if e = blAbsent(KeyOriginApplication, id, ErrOriginApplicationExists); e != nil {
			return nil, e
		}
		applicationIDs, scanErr := readTradeIndexRange(KeyOriginIndex, cf+":", versionField(o.OrderID, cv)+";")
		if scanErr != nil {
			return nil, scanErr
		}
		for _, existingID := range applicationIDs {
			var existing OriginApplication
			ok, readErr := readJSONState(KeyOriginApplication, existingID, &existing)
			if readErr != nil {
				return nil, readErr
			}
			if !ok || existing.ApplicationID != existingID || existing.OrderID != o.OrderID || existing.ContractVersion != cv || validateID(existing.OriginID) != nil {
				return nil, tradeCorrupted()
			}
			if existing.Status == TradeApplicationDraft || existing.Status == TradeApplicationPending {
				return nil, errors.New(ErrPendingOriginApplication)
			}
		}
		if pid, ok, e := tradeIndex(KeyOriginPending, cf); e != nil {
			return nil, e
		} else if ok {
			pending, pe := loadOriginApplication(o, pid)
			if pe != nil {
				return nil, tradeSpecializedLinked(pe)
			}
			if pending.ContractVersion != cv || (pending.Status != TradeApplicationDraft && pending.Status != TradeApplicationPending) {
				return nil, tradeCorrupted()
			}
			return nil, errors.New(ErrPendingOriginApplication)
		}
		rid, ok, e := tradeIndex(KeyOriginContractReservation, cf)
		if e != nil {
			return nil, e
		}
		if ok {
			if rid != q.OriginID {
				return nil, errors.New(ErrOriginIDReserved)
			}
			if e = requireTradeIndexValue(KeyOriginReservation, q.OriginID, cf); e != nil {
				return nil, e
			}
		} else {
			if c != nil {
				return nil, tradeCorrupted()
			}
			if e = blAbsent(KeyOriginReservation, q.OriginID, ErrOriginIDReserved); e != nil {
				return nil, e
			}
			if e = blAbsent(KeyOrigin, q.OriginID, ErrOriginIDReserved); e != nil {
				return nil, e
			}
			reserve = true
		}
		if c != nil && c.OriginID != q.OriginID {
			return nil, errors.New(ErrOriginIDReserved)
		}
		target, e := loadIdentityByID(q.InspectorID)
		if e != nil {
			return nil, e
		}
		if e = requireTradeRegulatoryAccess(target, o, ScopeOriginCertification); e != nil {
			return nil, e
		}
		a = &OriginApplication{ApplicationID: id, OriginID: q.OriginID, OrderID: o.OrderID, ContractVersion: cv, BaseVersion: q.BaseVersion, Revision: 1, ApplicantID: caller.IdentityID, InspectorID: q.InspectorID, OriginBusinessData: originData(snapshot.OrderData, q.OriginInput), Status: TradeApplicationDraft, ApplyReason: reason, CreatedAt: tx.Timestamp, UpdatedAt: tx.Timestamp}
	} else {
		if a.BaseVersion != current || (c != nil && c.OriginID != a.OriginID) {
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
		oldVersion = a.IssuedVersion
		switch m {
		case "UpdateOriginApplicationDraft":
			if a.Status != TradeApplicationDraft {
				return nil, errors.New(ErrInvalidOriginStatus)
			}
			if !validOriginInput(u.OriginInput) {
				return nil, errors.New(ErrInvalidArgument)
			}
			if a.OriginInput == u.OriginInput {
				return nil, errors.New(ErrOriginDataUnchanged)
			}
			a.OriginBusinessData = originData(snapshot.OrderData, u.OriginInput)
		case "SubmitOriginApplication":
			if a.Status != TradeApplicationDraft {
				return nil, errors.New(ErrInvalidOriginStatus)
			}
			target, e := loadIdentityByID(a.InspectorID)
			if e != nil {
				return nil, e
			}
			if e = requireTradeRegulatoryAccess(target, o, ScopeOriginCertification); e != nil {
				return nil, e
			}
			a.Status = TradeApplicationPending
			a.SubmittedAt = tx.Timestamp
		case "WithdrawOriginApplication":
			if a.Status != TradeApplicationDraft && a.Status != TradeApplicationPending {
				return nil, errors.New(ErrInvalidOriginStatus)
			}
			a.Status = TradeApplicationWithdrawn
			a.WithdrawReason = reason
			a.WithdrawnAt = tx.Timestamp
		case "ApproveOriginApplication", "RejectOriginApplication":
			if a.Status != TradeApplicationPending {
				return nil, errors.New(ErrInvalidOriginStatus)
			}
			auth, e := tradeAuthority(caller, o, ScopeOriginCertification, tx.Timestamp)
			if e != nil {
				return nil, e
			}
			a.ReviewerID = caller.IdentityID
			a.ReviewReason = reason
			a.ReviewedAt = tx.Timestamp
			a.Authority = auth
			if m == "RejectOriginApplication" {
				a.Status = TradeApplicationRejected
				break
			}
			if p.ExpectedOriginRevision != current {
				return nil, errors.New(ErrRevisionConflict)
			}
			if validateID(p.DocumentID) != nil {
				return nil, errors.New(ErrInvalidArgument)
			}
			f := p.DocumentFile
			if e = normalizeOriginFile(&f); e != nil {
				return nil, e
			}
			if c == nil {
				if e = blAbsent(KeyOrigin, a.OriginID, ErrOriginIDReserved); e != nil {
					return nil, e
				}
				if e = blAbsent(KeyDocument, p.DocumentID, ErrDocumentExists); e != nil {
					return nil, e
				}
				if e = blAbsent(KeyOriginDocumentUnique, p.DocumentID, ErrStateCorrupted); e != nil {
					return nil, e
				}
				if e = blAbsent(KeyOrderDocumentIndex, o.OrderID+":"+p.DocumentID, ErrStateCorrupted); e != nil {
					return nil, e
				}
				if e = blAbsent(KeyContractDocumentIndex, cf+":"+p.DocumentID, ErrStateCorrupted); e != nil {
					return nil, e
				}
				c = &OriginCertificate{OriginID: a.OriginID, OrderID: o.OrderID, ContractVersion: cv, ExporterID: o.ExporterID, ImporterID: o.ImporterID, DocumentID: p.DocumentID, Status: OriginIssued, IssuedAt: tx.Timestamp}
			} else {
				if e = tradeNext(c.Version); e != nil {
					return nil, e
				}
				if p.DocumentID != c.DocumentID {
					return nil, errors.New(ErrInvalidArgument)
				}
				if f.FileHash == old.FileHash {
					return nil, errors.New(ErrOriginFileUnchanged)
				}
				if tx.Timestamp < c.UpdatedAt {
					return nil, errors.New(ErrInvalidArgument)
				}
			}
			c.Version++
			c.Revision = c.Version
			c.UpdatedAt = tx.Timestamp
			a.Status = TradeApplicationApproved
			a.IssuedVersion = c.Version
			issued = &OriginVersion{OriginID: c.OriginID, ApplicationID: id, OrderID: o.OrderID, ContractVersion: cv, Version: c.Version, ExporterID: o.ExporterID, ImporterID: o.ImporterID, IssuerID: caller.IdentityID, Authority: auth, OriginBusinessData: a.OriginBusinessData, DocumentFile: f, DocumentID: c.DocumentID, DocumentVersion: c.Version, CreatedAt: tx.Timestamp, TxID: tx.TxID}
			issued.DataHash, e = originVersionHash(*issued)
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
	if e = blAbsent(KeyOriginAppHistory, versionField(id, a.Revision), ErrStateCorrupted); e != nil {
		return nil, e
	}
	if issued != nil {
		for _, x := range [][2]string{{KeyOriginVersion, versionField(c.OriginID, c.Version)}, {KeyOriginHistory, versionField(c.OriginID, c.Version)}, {KeyDocumentVersion, versionField(c.DocumentID, c.Version)}, {KeyDocumentHistory, versionField(c.DocumentID, c.Version)}} {
			if e = blAbsent(x[0], x[1], ErrStateCorrupted); e != nil {
				return nil, e
			}
		}
	}
	if create {
		if e = blAbsent(KeyOriginIndex, cf+":"+id, ErrStateCorrupted); e != nil {
			return nil, e
		}
		if reserve {
			if e = createJSONState(KeyOriginReservation, a.OriginID, cf); e != nil {
				return nil, e
			}
			if e = createJSONState(KeyOriginContractReservation, cf, a.OriginID); e != nil {
				return nil, e
			}
		}
		if e = createJSONState(KeyOriginApplication, id, a); e != nil {
			return nil, e
		}
		if e = createJSONState(KeyOriginPending, cf, id); e != nil {
			return nil, e
		}
		if e = createJSONState(KeyOriginIndex, cf+":"+id, id); e != nil {
			return nil, e
		}
	} else {
		if e = writeJSONState(KeyOriginApplication, id, a); e != nil {
			return nil, e
		}
		if a.Status != TradeApplicationDraft && a.Status != TradeApplicationPending {
			if e = deleteState(KeyOriginPending, cf); e != nil {
				return nil, e
			}
		}
	}
	if e = tradeHistory(KeyOriginAppHistory, "ORIGIN_APPLICATION", id, o, cv, a.Revision, oldVersion, a.IssuedVersion, oldStatus, a.Status, oldHash, hash, a.OriginID, reason, caller, ctx, tx); e != nil {
		return nil, e
	}
	if issued != nil {
		if current == 0 {
			if e = createJSONState(KeyOrigin, c.OriginID, c); e != nil {
				return nil, e
			}
			if e = createJSONState(KeyOriginUniqueContract, cf, c.OriginID); e != nil {
				return nil, e
			}
		} else {
			if e = writeJSONState(KeyOrigin, c.OriginID, c); e != nil {
				return nil, e
			}
		}
		if e = createJSONState(KeyOriginVersion, versionField(c.OriginID, c.Version), issued); e != nil {
			return nil, e
		}
		var oh, os string
		if old != nil {
			oh = old.DataHash
			os = OriginIssued
		}
		if e = tradeHistory(KeyOriginHistory, "ORIGIN", c.OriginID, o, cv, c.Revision, current, c.Version, os, c.Status, oh, issued.DataHash, id, reason, caller, ctx, tx); e != nil {
			return nil, e
		}
		if e = writeOriginDocument(c, a, old, issued, ctx, tx); e != nil {
			return nil, e
		}
	}
	r := TradeOperationResult{OrderID: o.OrderID, ContractVersion: cv, EntityType: "ORIGIN", EntityID: a.OriginID, ApplicationID: id, ApplicationStatus: a.Status, ApplicationRevision: a.Revision, ApplicationDataHash: hash, RequestID: ctx.RequestID, TxID: tx.TxID}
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
