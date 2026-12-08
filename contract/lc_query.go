package main

import (
	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"
)

type LCQueryRequest struct {
	OrderID       string `json:"order_id"`
	LCID          string `json:"lc_id"`
	ApplicationID string `json:"application_id"`
	AmendmentID   string `json:"amendment_id"`
	Version       int64  `json:"version"`
	StartVersion  int64  `json:"start_version"`
	StartRevision int64  `json:"start_revision"`
	Limit         int64  `json:"limit"`
	Cursor        string `json:"cursor"`
	FileHash      string `json:"file_hash"`
	DataHash      string `json:"data_hash"`
}

func authorizeLCQuery(id string) (*TradeOrder, error) {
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
	case RoleBank:
		e = requireOrderBank(caller, o)
	default:
		e = errors.New(ErrPermissionDenied)
	}
	if e != nil {
		if e.Error() == ErrPermissionDenied {
			return nil, errors.New(ErrOrderNotFound)
		}
		return nil, e
	}
	return o, nil
}
func lcQueryIndex(key, field, id string) error {
	v, ok, e := lcIndex(key, field)
	if e != nil {
		return e
	}
	if !ok || v != id {
		return errors.New(ErrStateCorrupted)
	}
	return nil
}
func queryLCApplication(o *TradeOrder, id string) (*LCApplication, error) {
	a, e := loadLCApplication(id)
	if e != nil {
		return nil, e
	}
	bad := errors.New(ErrStateCorrupted)
	if a.OrderID != o.OrderID {
		return nil, errors.New(ErrPermissionDenied)
	}
	if a.ContractVersion > o.Version || a.ApplicantID != o.ImporterID || a.BeneficiaryID != o.ExporterID || a.BankID != o.BankID || a.Revision == math.MaxInt64 {
		return nil, bad
	}
	s, e := loadOrderVersion(o.OrderID, a.ContractVersion)
	if e != nil {
		return nil, e
	}
	if e = validateOrderVersionRecord(o, s, a.ContractVersion); e != nil {
		return nil, e
	}
	if a.Amount != s.OrderData.Amount || a.Currency != s.OrderData.Currency {
		return nil, bad
	}
	if e = lcQueryIndex(KeyOrderLCApplicationIndex, o.OrderID+":"+id, id); e != nil {
		return nil, e
	}
	p, ok, e := lcIndex(KeyContractPendingLCApplication, versionField(o.OrderID, a.ContractVersion))
	if e != nil {
		return nil, e
	}
	pending := a.Status == LCApplicationStatusDraft || a.Status == LCApplicationStatusPending
	if pending != (ok && p == id) {
		return nil, bad
	}
	if a.Status == LCApplicationStatusApproved {
		l, _, e := loadOrderLCContext(o)
		if e != nil {
			return nil, e
		}
		if l.ApplicationID != id || l.LCID != a.IssuedLCID {
			return nil, bad
		}
	}
	return a, nil
}
func queryLCAmendment(l *LetterOfCredit, v *LCVersion, id string) (*LCAmendment, error) {
	a, e := loadLCAmendment(id)
	if e != nil {
		return nil, e
	}
	bad := errors.New(ErrStateCorrupted)
	if a.LCID != l.LCID || a.OrderID != l.OrderID {
		return nil, errors.New(ErrPermissionDenied)
	}
	if a.ApplicantID != l.ApplicantID || a.ProposedData.Amount != v.Amount || a.ProposedData.Currency != v.Currency || a.BaseVersion > l.Version || a.NewVersion > l.Version || a.UpdatedAt > l.UpdatedAt || (a.BankReviewerID != "" && a.BankReviewerID != l.BankID) || (a.BeneficiaryID != "" && a.BeneficiaryID != l.BeneficiaryID) {
		return nil, bad
	}
	pending := a.Status == LCAmendmentStatusPendingBank || a.Status == LCAmendmentStatusPendingBeneficiary
	if pending != (l.PendingAmendmentID == id) || (pending && a.BaseVersion != l.Version) {
		return nil, bad
	}
	if e = lcQueryIndex(KeyLCAmendmentIndex, l.LCID+":"+id, id); e != nil {
		return nil, e
	}
	if a.Status == LCAmendmentStatusAccepted {
		s, e := loadLCVersion(l.LCID, a.NewVersion)
		if e != nil {
			return nil, e
		}
		if s.AmendmentID != id || !reflect.DeepEqual(s.LCBusinessData, a.ProposedData) || s.DocumentFile != a.ProposedFile || s.CreatedAt != a.BeneficiaryAt {
			return nil, bad
		}
	}
	return a, nil
}
func queryLCVersion(l *LetterOfCredit, current *LCVersion, n int64) (*LCVersion, error) {
	if n < 1 {
		return nil, errors.New(ErrInvalidArgument)
	}
	if n > l.Version {
		return nil, errors.New(ErrVersionNotFound)
	}
	v, e := loadLCVersion(l.LCID, n)
	if e != nil {
		return nil, e
	}
	bad := errors.New(ErrStateCorrupted)
	if v.OrderID != l.OrderID || v.ContractVersion != l.ContractVersion || v.ApplicantID != l.ApplicantID || v.BeneficiaryID != l.BeneficiaryID || v.BankID != l.BankID || v.Amount != current.Amount || v.Currency != current.Currency || v.ContractDocumentID != current.ContractDocumentID || v.ContractDocumentVersion != current.ContractDocumentVersion || v.ContractDocumentHash != current.ContractDocumentHash || v.CreatedAt < l.IssuedAt || v.CreatedAt > l.UpdatedAt || v.TxID == "" {
		return nil, bad
	}
	if n > 1 {
		a, e := queryLCAmendment(l, current, v.AmendmentID)
		if e != nil {
			return nil, e
		}
		if a.Status != LCAmendmentStatusAccepted || a.NewVersion != n || v.OperatorID != l.BeneficiaryID || v.Operation != "AcceptLCAmendment" {
			return nil, bad
		}
	}
	return v, nil
}
func lcIndexPage(key, prefix, cursor string, limit int64, read func(string) (interface{}, error)) (interface{}, error) {
	if cursor != "" && validateID(cursor) != nil {
		return nil, errors.New(ErrInvalidArgument)
	}
	it, e := newLogicalIterator(key, prefix+":"+cursor, prefix+";")
	if e != nil {
		return nil, errors.New(ErrStateRead)
	}
	items := make([]interface{}, 0)
	next := ""
	more := false
	var failure error
	for it.HasNext() {
		k, f, b, e := it.Next()
		if e != nil {
			failure = logicalIteratorReadError(e)
			break
		}
		id := strings.TrimPrefix(f, prefix+":")
		var stored string
		if k != key || !strings.HasPrefix(f, prefix+":") || validateID(id) != nil || json.Unmarshal(b, &stored) != nil || stored != id {
			failure = errors.New(ErrStateCorrupted)
			break
		}
		if id <= cursor {
			continue
		}
		r, e := read(id)
		if e != nil {
			failure = e
			break
		}
		if r == nil {
			continue
		}
		if int64(len(items)) == limit {
			more = true
			break
		}
		items = append(items, r)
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
func lcNumberPage(start, total, limit int64, kind string, read func(int64) (interface{}, error)) (interface{}, error) {
	if start == 0 {
		start = 1
	}
	if total == math.MaxInt64 || start < 1 || start > total+1 {
		return nil, errors.New(ErrInvalidArgument)
	}
	items := make([]interface{}, 0)
	n := start
	for ; n <= total && int64(len(items)) < limit; n++ {
		r, e := read(n)
		if e != nil {
			return nil, e
		}
		items = append(items, r)
	}
	next := int64(0)
	if len(items) > 0 {
		next = n
	}
	return map[string]interface{}{"items": items, "total": total, "has_more": n <= total, "start_" + kind: start, "next_" + kind: next}, nil
}
func (c *CrossBorderTradeContract) queryLC(method string) protogo.Response {
	r, e := executeLCQuery(method)
	if e != nil {
		return sdk.Error(e.Error())
	}
	return documentQueryResponse(r)
}
func executeLCQuery(method string) (interface{}, error) {
	var q LCQueryRequest
	if e := decodeRequest(&q); e != nil {
		return nil, e
	}
	o, e := authorizeLCQuery(q.OrderID)
	if e != nil {
		if e.Error() == ErrPermissionDenied {
			return nil, errors.New(ErrOrderNotFound)
		}
		return nil, e
	}
	bad := errors.New(ErrStateCorrupted)
	limit, e := normalizeQueryLimit(q.Limit)
	if e != nil {
		return nil, e
	}
	switch method {
	case "ListLCApplications":
		return lcIndexPage(KeyOrderLCApplicationIndex, o.OrderID, q.Cursor, limit, func(id string) (interface{}, error) { return queryLCApplication(o, id) })
	case "GetLCApplication", "GetLCApplicationHistory":
		if validateID(q.ApplicationID) != nil {
			return nil, errors.New(ErrInvalidArgument)
		}
		a, e := queryLCApplication(o, q.ApplicationID)
		if e != nil {
			return nil, e
		}
		if method == "GetLCApplication" {
			return map[string]interface{}{"application": a, "is_current_contract": a.ContractVersion == o.Version}, nil
		}
		return lcNumberPage(q.StartRevision, a.Revision, limit, "revision", func(n int64) (interface{}, error) {
			var h LCApplicationHistory
			ok, e := readJSONState(KeyLCApplicationHistory, versionField(a.ApplicationID, n), &h)
			if e != nil {
				return nil, e
			}
			if !ok || h.ApplicationID != a.ApplicationID || h.OrderID != o.OrderID || h.Revision != n || h.Timestamp < a.CreatedAt || h.Timestamp > a.UpdatedAt || validateID(h.RequestID) != nil || h.TxID == "" {
				return nil, bad
			}
			if (h.OperatorRole != RoleImporter || h.OperatorID != a.ApplicantID) && (h.OperatorRole != RoleBank || h.OperatorID != a.BankID) {
				return nil, bad
			}
			if !validLCApplicationHistoryAction(&h) {
				return nil, bad
			}
			if n > 1 {
				var prev LCApplicationHistory
				ok, e := readJSONState(KeyLCApplicationHistory, versionField(a.ApplicationID, n-1), &prev)
				if e != nil {
					return nil, e
				}
				if !ok || prev.ApplicationID != a.ApplicationID || prev.OrderID != o.OrderID || prev.Revision != n-1 || prev.Timestamp > h.Timestamp || prev.NewStatus != h.OldStatus || !reflect.DeepEqual(&prev.NewData, h.OldData) {
					return nil, bad
				}
			}
			if n == a.Revision && (h.Timestamp != a.UpdatedAt || h.NewStatus != a.Status || !reflect.DeepEqual(h.NewData, a.LCBusinessData)) {
				return nil, bad
			}
			return h, nil
		})
	}
	if method != "GetLCByOrder" && validateID(q.LCID) != nil {
		return nil, errors.New(ErrInvalidArgument)
	}
	l, v, e := loadOrderLCContext(o)
	if e != nil {
		return nil, e
	}
	if method != "GetLCByOrder" && q.LCID != l.LCID {
		return nil, errors.New(ErrPermissionDenied)
	}
	if l.PendingAmendmentID != "" {
		if _, e = queryLCAmendment(l, v, l.PendingAmendmentID); e != nil {
			return nil, e
		}
	}
	switch method {
	case "GetLC", "GetLCByOrder":
		tx, e := getTransactionInfo()
		if e != nil {
			return nil, e
		}
		r, e := loadOrderSettlementContext(o, l.LCID)
		if e != nil {
			return nil, e
		}
		status := "NOT_SETTLED"
		if r != nil {
			status = SettlementStatusSettled
		}
		return map[string]interface{}{"lc": l, "effective_version": v, "is_expired": lcIsExpired(v, tx.Timestamp), "settlement_status": status}, nil
	case "GetLCVersion", "VerifyLCFileHash", "VerifyLCVersionHash":
		s, e := queryLCVersion(l, v, q.Version)
		if e != nil {
			return nil, e
		}
		if method == "GetLCVersion" {
			return map[string]interface{}{"version": s, "is_effective": s.Version == l.Version}, nil
		}
		hash, stored := q.FileHash, s.FileHash
		if method == "VerifyLCVersionHash" {
			hash, stored = q.DataHash, s.DataHash
		}
		hash = strings.ToLower(hash)
		if e = validatePDFHash(hash); e != nil {
			return nil, e
		}
		return map[string]interface{}{"lc_id": l.LCID, "version": s.Version, "stored_hash": stored, "provided_hash": hash, "matched": stored == hash, "is_effective": s.Version == l.Version}, nil
	case "ListLCVersions":
		return lcNumberPage(q.StartVersion, l.Version, limit, "version", func(n int64) (interface{}, error) { return queryLCVersion(l, v, n) })
	case "GetLCAmendment":
		if validateID(q.AmendmentID) != nil {
			return nil, errors.New(ErrInvalidArgument)
		}
		return queryLCAmendment(l, v, q.AmendmentID)
	case "ListLCAmendments":
		return lcIndexPage(KeyLCAmendmentIndex, l.LCID, q.Cursor, limit, func(id string) (interface{}, error) { return queryLCAmendment(l, v, id) })
	case "GetLCHistory":
		return lcNumberPage(q.StartRevision, l.Revision, limit, "revision", func(n int64) (interface{}, error) {
			var h LCHistory
			ok, e := readJSONState(KeyLCHistory, versionField(l.LCID, n), &h)
			if e != nil {
				return nil, e
			}
			if !ok || h.LCID != l.LCID || h.OrderID != o.OrderID || h.Revision != n || h.Timestamp < l.IssuedAt || h.Timestamp > l.UpdatedAt || validateID(h.RequestID) != nil || h.TxID == "" || h.NewVersion < 1 || h.NewVersion > l.Version {
				return nil, bad
			}
			if (h.OperatorRole != RoleImporter || h.OperatorID != l.ApplicantID) && (h.OperatorRole != RoleExporter || h.OperatorID != l.BeneficiaryID) && (h.OperatorRole != RoleBank || h.OperatorID != l.BankID) {
				return nil, bad
			}
			if h.ApplicationID != l.ApplicationID || !validLCHistoryAction(&h) {
				return nil, bad
			}
			if n > 1 {
				var prev LCHistory
				ok, e := readJSONState(KeyLCHistory, versionField(l.LCID, n-1), &prev)
				if e != nil {
					return nil, e
				}
				if !ok || prev.LCID != l.LCID || prev.OrderID != o.OrderID || prev.Revision != n-1 || prev.Timestamp > h.Timestamp || prev.NewVersion != h.OldVersion || prev.NewDataHash != h.OldDataHash {
					return nil, bad
				}
			}
			if n == l.Revision && (h.NewVersion != l.Version || h.Timestamp != l.UpdatedAt) {
				return nil, bad
			}
			s, e := queryLCVersion(l, v, h.NewVersion)
			if e != nil {
				return nil, e
			}
			if h.AmendmentID != "" {
				a, err := queryLCAmendment(l, v, h.AmendmentID)
				if err != nil {
					if err.Error() == ErrLCAmendmentNotFound || err.Error() == ErrPermissionDenied {
						return nil, bad
					}
					return nil, err
				}
				if !lcHistoryMatchesAmendment(&h, a) {
					return nil, bad
				}
			}
			if s.DataHash != h.NewDataHash {
				return nil, bad
			}
			if h.OldVersion > 0 {
				s, e = queryLCVersion(l, v, h.OldVersion)
				if e != nil {
					return nil, e
				}
				if s.DataHash != h.OldDataHash {
					return nil, bad
				}
			}
			return h, nil
		})
	}
	return nil, errors.New(ErrInvalidMethod)
}
