package main

import (
	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
	"encoding/json"
	"errors"
	"math"
	"reflect"
)

const (
	LCBeneficiaryStatusAccepted          = "ACCEPTED"
	LCBeneficiaryStatusObjected          = "OBJECTED"
	LCAmendmentStatusPendingBank         = "PENDING_BANK_REVIEW"
	LCAmendmentStatusBankRejected        = "BANK_REJECTED"
	LCAmendmentStatusPendingBeneficiary  = "PENDING_BENEFICIARY"
	LCAmendmentStatusBeneficiaryRejected = "BENEFICIARY_REJECTED"
	LCAmendmentStatusAccepted            = "ACCEPTED"
	KeyLCAmendment                       = "lc_amendment"
	KeyLCAmendmentIndex                  = "lc_idx_amendment"
	ErrLCNotFound                        = "ERR_LC_NOT_FOUND"
	ErrInvalidLCStatus                   = "ERR_INVALID_LC_STATUS"
	ErrInvalidLCBeneficiaryStatus        = "ERR_INVALID_LC_BENEFICIARY_STATUS"
	ErrLCAmendmentNotFound               = "ERR_LC_AMENDMENT_NOT_FOUND"
	ErrLCAmendmentAlreadyExists          = "ERR_LC_AMENDMENT_ALREADY_EXISTS"
	ErrPendingLCAmendment                = "ERR_PENDING_LC_AMENDMENT"
	ErrInvalidLCAmendmentStatus          = "ERR_INVALID_LC_AMENDMENT_STATUS"
)

type LCAmendment struct {
	AmendmentID       string         `json:"amendment_id"`
	LCID              string         `json:"lc_id"`
	OrderID           string         `json:"order_id"`
	BaseVersion       int64          `json:"base_version"`
	NewVersion        int64          `json:"new_version"`
	Revision          int64          `json:"revision"`
	ProposedData      LCBusinessData `json:"proposed_data"`
	ProposedFile      DocumentFile   `json:"proposed_file"`
	Status            string         `json:"status"`
	ApplicantID       string         `json:"applicant_id"`
	ApplyReason       string         `json:"apply_reason"`
	AppliedAt         int64          `json:"applied_at"`
	BankReviewerID    string         `json:"bank_reviewer_id"`
	BankReason        string         `json:"bank_reason"`
	BankReviewedAt    int64          `json:"bank_reviewed_at"`
	BeneficiaryID     string         `json:"beneficiary_id"`
	BeneficiaryReason string         `json:"beneficiary_reason"`
	BeneficiaryAt     int64          `json:"beneficiary_at"`
	UpdatedAt         int64          `json:"updated_at"`
}
type LCWriteRequest struct {
	RequestID        string `json:"request_id"`
	OrderID          string `json:"order_id"`
	LCID             string `json:"lc_id"`
	ExpectedRevision int64  `json:"expected_revision"`
	Reason           string `json:"reason"`
}
type LCAmendmentRequest struct {
	LCWriteRequest
	AmendmentID string `json:"amendment_id"`
}
type LCAmendmentReviewRequest struct {
	LCAmendmentRequest
	ExpectedAmendmentRevision int64 `json:"expected_amendment_revision"`
}
type ProposeLCAmendmentRequest struct {
	LCAmendmentRequest
	LCTermsInput
}
type ApproveLCAmendmentRequest struct {
	LCAmendmentReviewRequest
	DocumentFile
}

func lcAmendmentMethod(m string) bool {
	switch m {
	case "AcceptLC", "ObjectLC", "ProposeLCAmendment", "ApproveLCAmendment", "RejectLCAmendment", "AcceptLCAmendment", "RejectLCAmendmentByBeneficiary":
		return true
	}
	return false
}
func validLCAmendmentReplay(m string, r *LCOperationResult) bool {
	if validateID(r.LCID) != nil || validateID(r.ApplicationID) != nil || r.ContractVersion < 1 || r.LCVersion < 1 || r.LCRevision < 2 || r.LCStatus != LCStatusIssued || r.ApplicationStatus != LCApplicationStatusApproved || r.ApplicationRevision < 3 {
		return false
	}
	switch r.BeneficiaryStatus {
	case LCBeneficiaryStatusPending, LCBeneficiaryStatusAccepted, LCBeneficiaryStatusObjected:
	default:
		return false
	}
	if m == "AcceptLC" || m == "ObjectLC" {
		want := LCBeneficiaryStatusAccepted
		if m == "ObjectLC" {
			want = LCBeneficiaryStatusObjected
		}
		return r.BeneficiaryStatus == want && r.AmendmentID == "" && r.AmendmentRevision == 0 && r.AmendmentStatus == ""
	}
	if validateID(r.AmendmentID) != nil {
		return false
	}
	switch m {
	case "ProposeLCAmendment":
		return r.AmendmentRevision == 1 && r.AmendmentStatus == LCAmendmentStatusPendingBank
	case "ApproveLCAmendment":
		return r.AmendmentRevision == 2 && r.AmendmentStatus == LCAmendmentStatusPendingBeneficiary
	case "RejectLCAmendment":
		return r.AmendmentRevision == 2 && r.AmendmentStatus == LCAmendmentStatusBankRejected
	case "AcceptLCAmendment":
		return r.AmendmentRevision == 3 && r.AmendmentStatus == LCAmendmentStatusAccepted && r.LCVersion > 1 && r.BeneficiaryStatus == LCBeneficiaryStatusAccepted
	case "RejectLCAmendmentByBeneficiary":
		return r.AmendmentRevision == 3 && r.AmendmentStatus == LCAmendmentStatusBeneficiaryRejected
	}
	return false
}
func loadLC(id string) (*LetterOfCredit, error) {
	var l LetterOfCredit
	ok, e := readJSONState(KeyLC, id, &l)
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, errors.New(ErrLCNotFound)
	}
	if validateID(id) != nil || validateID(l.ApplicantID) != nil || validateID(l.BeneficiaryID) != nil || validateID(l.BankID) != nil || (l.PendingAmendmentID != "" && validateID(l.PendingAmendmentID) != nil) || l.LCID != id || l.Version < 1 || l.Revision < l.Version || l.IssuedAt <= 0 || l.UpdatedAt < l.IssuedAt || validateID(l.OrderID) != nil || validateID(l.ApplicationID) != nil || l.ContractVersion < 1 {
		return nil, errors.New(ErrStateCorrupted)
	}
	switch l.BeneficiaryStatus {
	case LCBeneficiaryStatusPending:
		if l.BeneficiaryAt != 0 || l.BeneficiaryReason != "" {
			return nil, errors.New(ErrStateCorrupted)
		}
	case LCBeneficiaryStatusAccepted, LCBeneficiaryStatusObjected:
		if l.BeneficiaryAt < l.IssuedAt || l.BeneficiaryAt > l.UpdatedAt || validateReason(l.BeneficiaryReason, l.BeneficiaryStatus == LCBeneficiaryStatusObjected) != nil {
			return nil, errors.New(ErrStateCorrupted)
		}
	default:
		return nil, errors.New(ErrStateCorrupted)
	}
	return &l, nil
}
func loadLCVersion(id string, n int64) (*LCVersion, error) {
	var v LCVersion
	ok, e := readJSONState(KeyLCVersion, versionField(id, n), &v)
	if e != nil {
		return nil, e
	}
	if !ok || v.LCID != id || v.Version != n || v.CreatedAt <= 0 {
		return nil, errors.New(ErrStateCorrupted)
	}
	h := v.DataHash
	v.DataHash = ""
	computed, e := hashJSON(&v)
	v.DataHash = h
	if e != nil {
		return nil, e
	}
	if h != computed {
		return nil, errors.New(ErrStateCorrupted)
	}
	f := v.DocumentFile
	t := v.LCTermsInput
	t.RequiredDocuments = append([]string(nil), t.RequiredDocuments...)
	if normalizeLCFile(&f) != nil || f != v.DocumentFile || normalizeLCTermsAt(&t, v.CreatedAt, v.Version == 1) != nil || !reflect.DeepEqual(t, v.LCTermsInput) {
		return nil, errors.New(ErrStateCorrupted)
	}
	return &v, nil
}
func loadLCAmendment(id string) (*LCAmendment, error) {
	var a LCAmendment
	ok, e := readJSONState(KeyLCAmendment, id, &a)
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, errors.New(ErrLCAmendmentNotFound)
	}
	if !validStoredLCAmendment(&a) || a.AmendmentID != id || a.BaseVersion < 1 || a.AppliedAt <= 0 || a.UpdatedAt < a.AppliedAt {
		return nil, errors.New(ErrStateCorrupted)
	}
	return &a, nil
}
func validStoredLCAmendment(a *LCAmendment) bool {
	if validateID(a.AmendmentID) != nil || validateID(a.LCID) != nil || validateID(a.OrderID) != nil || validateID(a.ApplicantID) != nil || a.ProposedData.Amount <= 0 || a.ProposedData.Currency == "" || validateReason(a.ApplyReason, true) != nil {
		return false
	}
	t := a.ProposedData.LCTermsInput
	t.RequiredDocuments = append([]string(nil), t.RequiredDocuments...)
	if normalizeLCTermsAt(&t, a.AppliedAt, false) != nil || !reflect.DeepEqual(t, a.ProposedData.LCTermsInput) {
		return false
	}
	noBank := a.BankReviewerID == "" && a.BankReason == "" && a.BankReviewedAt == 0
	noBeneficiary := a.BeneficiaryID == "" && a.BeneficiaryReason == "" && a.BeneficiaryAt == 0
	bankOK := validateID(a.BankReviewerID) == nil && a.BankReviewedAt >= a.AppliedAt && a.BankReviewedAt <= a.UpdatedAt && validateReason(a.BankReason, a.Status == LCAmendmentStatusBankRejected) == nil
	beneficiaryOK := validateID(a.BeneficiaryID) == nil && a.BeneficiaryAt >= a.BankReviewedAt && a.BeneficiaryAt == a.UpdatedAt && validateReason(a.BeneficiaryReason, a.Status == LCAmendmentStatusBeneficiaryRejected) == nil
	f := a.ProposedFile
	fileOK := normalizeLCFile(&f) == nil && f == a.ProposedFile
	switch a.Status {
	case LCAmendmentStatusPendingBank:
		return a.Revision == 1 && a.NewVersion == 0 && noBank && noBeneficiary && a.ProposedFile == (DocumentFile{}) && a.UpdatedAt == a.AppliedAt
	case LCAmendmentStatusBankRejected:
		return a.Revision == 2 && a.NewVersion == 0 && bankOK && noBeneficiary && a.ProposedFile == (DocumentFile{}) && a.UpdatedAt == a.BankReviewedAt
	case LCAmendmentStatusPendingBeneficiary:
		return a.Revision == 2 && a.NewVersion == 0 && bankOK && noBeneficiary && fileOK && a.UpdatedAt == a.BankReviewedAt
	case LCAmendmentStatusBeneficiaryRejected:
		return a.Revision == 3 && a.NewVersion == 0 && bankOK && beneficiaryOK && fileOK
	case LCAmendmentStatusAccepted:
		return a.Revision == 3 && a.BaseVersion < math.MaxInt64 && a.NewVersion == a.BaseVersion+1 && bankOK && beneficiaryOK && fileOK
	}
	return false
}
func (c *CrossBorderTradeContract) lcAmendment(m string) protogo.Response {
	b, e := executeLCAmendment(m)
	if e != nil {
		return sdk.Error(e.Error())
	}
	return sdk.Success(b)
}
func executeLCAmendment(m string) ([]byte, error) {
	var r LCWriteRequest
	var aid string
	var ar int64
	var terms LCTermsInput
	var file DocumentFile
	var payload interface{}
	switch m {
	case "AcceptLC", "ObjectLC":
		var x LCWriteRequest
		if e := decodeRequest(&x); e != nil {
			return nil, e
		}
		r = x
		payload = x
	case "ProposeLCAmendment":
		var x ProposeLCAmendmentRequest
		if e := decodeRequest(&x); e != nil {
			return nil, e
		}
		r = x.LCWriteRequest
		aid = x.AmendmentID
		terms = x.LCTermsInput
		payload = x
	case "ApproveLCAmendment":
		var x ApproveLCAmendmentRequest
		if e := decodeRequest(&x); e != nil {
			return nil, e
		}
		r = x.LCWriteRequest
		aid = x.AmendmentID
		ar = x.ExpectedAmendmentRevision
		file = x.DocumentFile
		payload = x
	default:
		var x LCAmendmentReviewRequest
		if e := decodeRequest(&x); e != nil {
			return nil, e
		}
		r = x.LCWriteRequest
		aid = x.AmendmentID
		ar = x.ExpectedAmendmentRevision
		payload = x
	}
	if validateID(r.OrderID) != nil || validateID(r.LCID) != nil || (m != "AcceptLC" && m != "ObjectLC" && validateID(aid) != nil) {
		return nil, errors.New(ErrInvalidArgument)
	}
	caller, e := getCallerIdentity()
	if e != nil {
		return nil, e
	}
	o, e := loadOrder(r.OrderID)
	if e != nil {
		return nil, e
	}
	switch m {
	case "ProposeLCAmendment":
		e = requireOrderImporter(caller, o)
	case "ApproveLCAmendment", "RejectLCAmendment":
		e = requireOrderBank(caller, o)
	default:
		e = requireOrderExporter(caller, o)
	}
	if e != nil {
		return nil, e
	}
	ctx, e := newIdempotencyContext(caller, r.RequestID, m, r.OrderID, payload)
	if e != nil {
		return nil, e
	}
	if b, replay, e := checkIdempotency(ctx); e != nil || replay {
		return b, e
	}
	l, e := loadLC(r.LCID)
	if e != nil {
		return nil, e
	}
	if l.OrderID != o.OrderID {
		return nil, errors.New(ErrPermissionDenied)
	}
	if l.Status != LCStatusIssued {
		return nil, errors.New(ErrInvalidLCStatus)
	}
	if e = requireOrderStatus(o, OrderStatusConfirmed); e != nil {
		return nil, e
	}
	linked, v, e := loadOrderLCContext(o)
	if e != nil {
		return nil, e
	}
	if linked.LCID != l.LCID {
		return nil, errors.New(ErrStateCorrupted)
	}
	l = linked
	if e = ensureLCContentUnlocked(o, l); e != nil {
		return nil, e
	}
	app, e := loadLCApplication(l.ApplicationID)
	if e != nil {
		return nil, e
	}
	if l.PendingAmendmentID != "" {
		p, err := loadLCAmendment(l.PendingAmendmentID)
		if err != nil {
			return nil, err
		}
		ix, exists, err := lcIndex(KeyLCAmendmentIndex, l.LCID+":"+p.AmendmentID)
		if err != nil {
			return nil, err
		}
		if !exists || ix != p.AmendmentID || p.LCID != l.LCID || p.OrderID != l.OrderID || p.BaseVersion != l.Version || p.ApplicantID != l.ApplicantID || (p.Status != LCAmendmentStatusPendingBank && p.Status != LCAmendmentStatusPendingBeneficiary) || (p.Status == LCAmendmentStatusPendingBeneficiary && p.BankReviewerID != l.BankID) {
			return nil, errors.New(ErrStateCorrupted)
		}
	}
	if r.ExpectedRevision != l.Revision {
		return nil, errors.New(ErrRevisionConflict)
	}
	tx, e := getTransactionInfo()
	if e != nil {
		return nil, e
	}
	if l.Revision == math.MaxInt64 || tx.Timestamp < l.UpdatedAt {
		return nil, errors.New(ErrStateCorrupted)
	}
	if e = validateReason(r.Reason, m == "ObjectLC" || m == "ProposeLCAmendment" || m == "RejectLCAmendment" || m == "RejectLCAmendmentByBeneficiary"); e != nil {
		return nil, e
	}
	oldVersion, oldHash, oldStatus := l.Version, v.DataHash, l.BeneficiaryStatus
	var a *LCAmendment
	var next *LCVersion
	switch m {
	case "AcceptLC", "ObjectLC":
		if l.PendingAmendmentID != "" {
			return nil, errors.New(ErrPendingLCAmendment)
		}
		if l.BeneficiaryStatus == LCBeneficiaryStatusAccepted || (m == "ObjectLC" && l.BeneficiaryStatus != LCBeneficiaryStatusPending) {
			return nil, errors.New(ErrInvalidLCBeneficiaryStatus)
		}
		l.BeneficiaryStatus = LCBeneficiaryStatusAccepted
		if m == "ObjectLC" {
			l.BeneficiaryStatus = LCBeneficiaryStatusObjected
		}
		l.BeneficiaryAt = tx.Timestamp
		l.BeneficiaryReason = r.Reason
	case "ProposeLCAmendment":
		if l.PendingAmendmentID != "" {
			return nil, errors.New(ErrPendingLCAmendment)
		}
		if exists, e := stateExists(KeyLCAmendment, aid); e != nil {
			return nil, e
		} else if exists {
			return nil, errors.New(ErrLCAmendmentAlreadyExists)
		}
		if e = normalizeLCTermsAt(&terms, tx.Timestamp, false); e != nil {
			return nil, e
		}
		a = &LCAmendment{AmendmentID: aid, LCID: l.LCID, OrderID: o.OrderID, BaseVersion: l.Version, Revision: 1, ProposedData: LCBusinessData{v.Amount, v.Currency, terms}, Status: LCAmendmentStatusPendingBank, ApplicantID: caller.IdentityID, ApplyReason: r.Reason, AppliedAt: tx.Timestamp, UpdatedAt: tx.Timestamp}
		l.PendingAmendmentID = aid
	default:
		if l.PendingAmendmentID != aid {
			return nil, errors.New(ErrInvalidLCAmendmentStatus)
		}
		a, e = loadLCAmendment(aid)
		if e != nil {
			return nil, e
		}
		idx, ok, e := lcIndex(KeyLCAmendmentIndex, l.LCID+":"+aid)
		if e != nil {
			return nil, e
		}
		if !ok || idx != aid || a.LCID != l.LCID || a.OrderID != o.OrderID || a.BaseVersion != l.Version || a.NewVersion != 0 || a.ApplicantID != l.ApplicantID || a.ProposedData.Amount != v.Amount || a.ProposedData.Currency != v.Currency || a.UpdatedAt > tx.Timestamp {
			return nil, errors.New(ErrStateCorrupted)
		}
		if ar != a.Revision {
			return nil, errors.New(ErrRevisionConflict)
		}
		oldStatus = a.Status
		switch m {
		case "ApproveLCAmendment", "RejectLCAmendment":
			if a.Status != LCAmendmentStatusPendingBank || a.Revision != 1 {
				return nil, errors.New(ErrInvalidLCAmendmentStatus)
			}
			a.BankReviewerID = caller.IdentityID
			a.BankReason = r.Reason
			a.BankReviewedAt = tx.Timestamp
			a.Status = LCAmendmentStatusBankRejected
			if m == "ApproveLCAmendment" {
				if e = normalizeLCTermsAt(&a.ProposedData.LCTermsInput, tx.Timestamp, false); e != nil {
					return nil, e
				}
				if e = normalizeLCFile(&file); e != nil {
					return nil, e
				}
				if reflect.DeepEqual(a.ProposedData, v.LCBusinessData) && file.FileHash == v.FileHash {
					return nil, errors.New(ErrLCDataUnchanged)
				}
				a.ProposedFile = file
				a.Status = LCAmendmentStatusPendingBeneficiary
			} else {
				l.PendingAmendmentID = ""
			}
		case "AcceptLCAmendment", "RejectLCAmendmentByBeneficiary":
			if a.Status != LCAmendmentStatusPendingBeneficiary || a.Revision != 2 || a.BankReviewerID != l.BankID {
				return nil, errors.New(ErrInvalidLCAmendmentStatus)
			}
			a.BeneficiaryID = caller.IdentityID
			a.BeneficiaryReason = r.Reason
			a.BeneficiaryAt = tx.Timestamp
			a.Status = LCAmendmentStatusBeneficiaryRejected
			l.PendingAmendmentID = ""
			if m == "AcceptLCAmendment" {
				if e = normalizeLCTermsAt(&a.ProposedData.LCTermsInput, tx.Timestamp, false); e != nil {
					return nil, e
				}
				if e = normalizeLCFile(&a.ProposedFile); e != nil {
					return nil, e
				}
				if reflect.DeepEqual(a.ProposedData, v.LCBusinessData) && a.ProposedFile.FileHash == v.FileHash {
					return nil, errors.New(ErrLCDataUnchanged)
				}
				if l.Version == math.MaxInt64 {
					return nil, errors.New(ErrStateCorrupted)
				}
				nv := *v
				nv.Version++
				nv.LCBusinessData = a.ProposedData
				nv.DocumentFile = a.ProposedFile
				nv.AmendmentID = aid
				nv.OperatorID = caller.IdentityID
				nv.Operation = m
				nv.CreatedAt = tx.Timestamp
				nv.TxID = tx.TxID
				nv.DataHash = ""
				nv.DataHash, e = hashJSON(&nv)
				if e != nil {
					return nil, e
				}
				next = &nv
				l.Version = nv.Version
				a.NewVersion = nv.Version
				a.Status = LCAmendmentStatusAccepted
				l.BeneficiaryStatus = LCBeneficiaryStatusAccepted
				l.BeneficiaryAt = tx.Timestamp
				l.BeneficiaryReason = r.Reason
			}
		}
		a.Revision++
		a.UpdatedAt = tx.Timestamp
	}
	l.Revision++
	l.UpdatedAt = tx.Timestamp
	newStatus := l.BeneficiaryStatus
	newHash := oldHash
	if next != nil {
		newHash = next.DataHash
		if e = createJSONState(KeyLCVersion, versionField(l.LCID, l.Version), next); e != nil {
			return nil, e
		}
	}
	if a != nil {
		newStatus = a.Status
		if m == "ProposeLCAmendment" {
			oldStatus = ""
			if e = createJSONState(KeyLCAmendment, aid, a); e != nil {
				return nil, e
			}
			if e = createJSONState(KeyLCAmendmentIndex, l.LCID+":"+aid, aid); e != nil {
				return nil, e
			}
		} else if e = writeJSONState(KeyLCAmendment, aid, a); e != nil {
			return nil, e
		}
	}
	if e = writeJSONState(KeyLC, l.LCID, l); e != nil {
		return nil, e
	}
	h := LCHistory{LCID: l.LCID, OrderID: o.OrderID, ApplicationID: l.ApplicationID, AmendmentID: aid, Revision: l.Revision, OldVersion: oldVersion, NewVersion: l.Version, Action: m, OperatorID: caller.IdentityID, OperatorRole: caller.Role, OldStatus: oldStatus, NewStatus: newStatus, OldDataHash: oldHash, NewDataHash: newHash, Reason: r.Reason, RequestID: ctx.RequestID, TxID: tx.TxID, Timestamp: tx.Timestamp}
	if e = createJSONState(KeyLCHistory, versionField(l.LCID, l.Revision), &h); e != nil {
		return nil, e
	}
	result := LCOperationResult{OrderID: o.OrderID, ContractVersion: o.Version, ApplicationID: app.ApplicationID, ApplicationStatus: app.Status, ApplicationRevision: app.Revision, LCID: l.LCID, LCStatus: l.Status, LCVersion: l.Version, LCRevision: l.Revision, BeneficiaryStatus: l.BeneficiaryStatus, RequestID: ctx.RequestID, TxID: tx.TxID}
	if a != nil {
		result.AmendmentID = aid
		result.AmendmentStatus = a.Status
		result.AmendmentRevision = a.Revision
	}
	b, e := json.Marshal(&result)
	if e != nil {
		return nil, errors.New(ErrJSONEncode)
	}
	if e = createRequestRecord(&OrderRequestRecord{RequestID: ctx.RequestID, CallerID: ctx.CallerID, Method: m, OrderID: o.OrderID, PayloadHash: ctx.PayloadHash, Result: string(b), TxID: tx.TxID, CreatedAt: tx.Timestamp}); e != nil {
		return nil, e
	}
	return b, nil
}
