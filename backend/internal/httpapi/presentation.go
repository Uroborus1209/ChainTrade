package httpapi

import (
	"context"
	"cross_border_trade_app/internal/accounts"
	"cross_border_trade_app/internal/chain"
	"cross_border_trade_app/internal/config"
	"cross_border_trade_app/internal/files"
	"cross_border_trade_app/internal/operations"
	"cross_border_trade_app/internal/orderinput"
	"encoding/json"
	"errors"
	"github.com/gin-gonic/gin"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
)

type PresentationQueries interface {
	PresentationRead(context.Context, string, string, chain.PresentationQuery) (json.RawMessage, error)
}
type PresentationDocuments interface {
	Document(context.Context, string, string, string) (json.RawMessage, error)
}
type PresentationService struct {
	Customs    CustomsService
	Queries    PresentationQueries
	Documents  PresentationDocuments
	Files      *files.Store
	Operations operations.Store
}

func presentationError(c *gin.Context, e error) {
	var b *chain.BusinessError
	if errors.As(e, &b) {
		switch b.Code {
		case "ERR_PRESENTATION_NOT_FOUND", "ERR_SETTLEMENT_NOT_FOUND":
			c.JSON(404, gin.H{"error": b.Code})
			return
		}
	}
	orderFileError(c, e)
}
func presentationQ(c *gin.Context) (chain.PresentationQuery, bool) {
	q := chain.PresentationQuery{OrderID: c.Param("id"), PresentationID: c.Param("pid"), SettlementID: c.Param("sid")}
	if !readID.MatchString(q.OrderID) {
		return q, false
	}
	for _, v := range []string{q.PresentationID, q.SettlementID} {
		if v != "" && !readID.MatchString(v) {
			return q, false
		}
	}
	return q, true
}
func presentationPage(q *chain.PresentationQuery, raw, mode string) bool {
	if mode == "eligibility" {
		if raw == "" {
			return true
		}
		p, e := url.ParseQuery(raw)
		if e != nil || len(p) != 1 || len(p["presentation_id"]) != 1 || !readID.MatchString(p.Get("presentation_id")) {
			return false
		}
		q.PresentationID = p.Get("presentation_id")
		return true
	}
	if mode == "cursor" {
		p, e := url.ParseQuery(raw)
		if e != nil || p.Has("contract_version") {
			return false
		}
	}
	var x chain.InspectionOriginQuery
	if !ioPage(&x, raw, mode) {
		return false
	}
	q.StartRevision = x.StartRevision
	q.Cursor = x.Cursor
	q.Limit = x.Limit
	q.FileHash = x.FileHash
	q.DataHash = x.DataHash
	if mode == "hash" && q.DataHash == "" {
		return false
	}
	return true
}
func (s PresentationService) detail(ctx context.Context, a accounts.Account, q chain.PresentationQuery) (chain.PresentationDetail, error) {
	raw, e := s.Queries.PresentationRead(ctx, a.Username, "GetLCPresentation", q)
	if e != nil {
		return chain.PresentationDetail{}, e
	}
	return chain.ParsePresentation(raw, q)
}
func invoiceBusinessFile(k files.BusinessKey, f chain.DocumentFile) files.BusinessFile {
	return files.BusinessFile{Key: k, Category: "COMMERCIAL_INVOICE", Name: f.Name, Hash: f.Hash, URI: f.URI}
}
func (s PresentationService) invoiceFile(d chain.PresentationDetail) (files.BusinessFile, error) {
	p := d.Presentation
	k := files.BusinessKey{Type: "COMMERCIAL_INVOICE_REVISION", ID: p.PresentationID, Version: p.Revision}
	i := p.Invoice
	if d.Snapshot != nil {
		k.Type = "COMMERCIAL_INVOICE_SNAPSHOT"
		k.Version = d.Snapshot.SubmitRevision
		i = d.Snapshot.Invoice
	}
	if i == nil {
		return files.BusinessFile{}, files.ErrMissing
	}
	return invoiceBusinessFile(k, i.DocumentFile), nil
}
func fileLookup(a accounts.Account, b files.BusinessFile) files.BusinessLookup {
	return func(_ context.Context, owner int64, k files.BusinessKey) (files.BusinessFile, error) {
		if owner != a.ID || k != b.Key {
			return files.BusinessFile{}, files.ErrInvalid
		}
		return b, nil
	}
}
func (s PresentationService) checkFile(ctx context.Context, a accounts.Account, b files.BusinessFile) error {
	v, e := s.Files.InspectBusiness(ctx, a.ID, b.Key, fileLookup(a, b))
	if e != nil {
		return e
	}
	if v.Status != "MATCH" {
		return files.ErrIntegrity
	}
	return nil
}
func docCategory(typ string) string {
	switch typ {
	case "TRADE_CONTRACT":
		return "CONTRACT"
	case "BILL_OF_LADING", "CERTIFICATE_OF_ORIGIN", "CUSTOMS_DECLARATION":
		return typ
	}
	return ""
}
func (s PresentationService) checkDocuments(ctx context.Context, a accounts.Account, order string, cv int64, docs []chain.PresentationDoc, linked bool) error {
	for _, v := range docs {
		raw, e := s.Documents.Document(ctx, a.Username, order, v.ID)
		if e != nil {
			return e
		}
		var d chain.DocumentDetail
		if json.Unmarshal(raw, &d) != nil || d.Document.ID != v.ID || d.Document.OrderID != order || d.Document.ContractVersion != cv || d.Document.Type != v.Type || d.Effective == nil || d.Effective.Version != v.Version || d.Effective.ID != v.ID || d.Effective.Status != "APPROVED" || d.Document.EffectiveVersion != v.Version || linked && (v.ContractVersion != cv || v.DocumentFile != d.Effective.DocumentFile) {
			return chain.ErrProtocol
		}
		b := files.BusinessFile{Key: files.BusinessKey{Type: "PRESENTATION_DOCUMENT", ID: v.ID, Version: v.Version}, Category: docCategory(v.Type), Name: d.Effective.Name, Hash: d.Effective.Hash, URI: d.Effective.URI}
		if e = s.checkFile(ctx, a, b); e != nil {
			return e
		}
	}
	return nil
}
func (s PresentationService) preflight(ctx context.Context, a accounts.Account, method string, q chain.PresentationQuery, p []byte) error {
	switch method {
	case "CreateLCPresentation", "UpdateLCPresentationDraft":
		var v struct {
			ContractVersion int64                   `json:"contract_version"`
			Documents       []chain.PresentationDoc `json:"documents"`
		}
		if json.Unmarshal(p, &v) != nil {
			return chain.ErrProtocol
		}
		return s.checkDocuments(ctx, a, q.OrderID, v.ContractVersion, v.Documents, false)
	case "SubmitLCPresentation", "ApproveLCPresentation":
		d, e := s.detail(ctx, a, q)
		if e != nil {
			return e
		}
		var v struct {
			Expected        int64 `json:"expected_revision"`
			ContractVersion int64 `json:"contract_version"`
		}
		if json.Unmarshal(p, &v) != nil || v.Expected != d.Presentation.Revision || v.ContractVersion != d.Presentation.ContractVersion {
			return &chain.BusinessError{Code: "ERR_REVISION_CONFLICT"}
		}
		docs, i := d.Presentation.Documents, d.Presentation.Invoice
		if method == "ApproveLCPresentation" {
			if d.Snapshot == nil {
				return chain.ErrProtocol
			}
			docs, i = d.Snapshot.Documents, d.Snapshot.Invoice
		}
		if e = s.checkDocuments(ctx, a, q.OrderID, v.ContractVersion, docs, true); e != nil {
			return e
		}
		if i != nil {
			b, e := s.invoiceFile(d)
			if e != nil {
				return e
			}
			return s.checkFile(ctx, a, b)
		}
	}
	return nil
}
func (s PresentationService) ReferenceStatus(ctx context.Context, a accounts.Account, o operations.Operation) string {
	if !chain.IsPresentationMethod(o.Method) {
		return s.Customs.ReferenceStatus(ctx, a, o)
	}
	if o.Outcome != "SUCCESS" {
		return "NOT_CONFIRMED"
	}
	switch o.Method {
	case "CreateLCPresentation", "UpdateLCPresentationDraft":
		var p struct {
			Invoice *chain.DocumentFile `json:"invoice"`
		}
		if json.Unmarshal(o.Payload, &p) != nil {
			return "PENDING_RECONCILIATION"
		}
		if p.Invoice == nil {
			return "NOT_REQUIRED"
		}
	case "SubmitLCPresentation":
	default:
		return "NOT_REQUIRED"
	}
	required, e := s.record(ctx, a, o)
	if e != nil {
		return "PENDING_RECONCILIATION"
	}
	if !required {
		return "NOT_REQUIRED"
	}
	return "RECORDED"
}
func (s PresentationService) record(ctx context.Context, a accounts.Account, o operations.Operation) (bool, error) {
	if a.ID != o.AccountID || a.IdentityID != o.IdentityID || o.Outcome != "SUCCESS" || !chain.AllowedPresentationMethod(a.Username, o.Method) || s.Operations.Gateway == nil {
		return false, files.ErrInvalid
	}
	var r chain.PresentationResult
	if json.Unmarshal(o.Result, &r) != nil || r.OrderID != o.BusinessID || r.RequestID != o.RequestID || r.TxID != o.TxID {
		return false, chain.ErrProtocol
	}
	cmd := chain.Command{Method: o.Method, BusinessID: o.BusinessID, RequestID: o.RequestID, Payload: o.Payload}
	ev, e := s.Operations.Gateway.Verify(ctx, a.Username, o.TxID, cmd)
	if e != nil || ev.Outcome != "SUCCESS" || ev.TxID != o.TxID || !config.EqualJSON(ev.Result, o.Result) {
		return false, chain.ErrUnconfirmed
	}
	q := chain.PresentationQuery{OrderID: r.OrderID, PresentationID: r.PresentationID, StartRevision: r.Revision, Limit: 1}
	raw, e := s.Queries.PresentationRead(ctx, a.Username, "GetLCPresentationHistory", q)
	if e != nil {
		return false, e
	}
	h, e := chain.PresentationHistoryMatch(raw, cmd, r, a.IdentityID, a.Role)
	if e != nil {
		return false, e
	}
	d, e := s.detail(ctx, a, q)
	if e != nil {
		return false, e
	}
	var i *chain.PresentationInvoice
	k := files.BusinessKey{Type: "COMMERCIAL_INVOICE_REVISION", ID: r.PresentationID, Version: r.Revision}
	if o.Method == "SubmitLCPresentation" {
		if d.Snapshot == nil || d.Snapshot.TxID != o.TxID || d.Snapshot.SubmitRevision != r.Revision || d.Snapshot.DataHash != r.SnapshotHash {
			return false, chain.ErrUnconfirmed
		}
		i = d.Snapshot.Invoice
		k.Type = "COMMERCIAL_INVOICE_SNAPSHOT"
	} else {
		var p struct {
			Invoice *chain.DocumentFile `json:"invoice"`
		}
		if json.Unmarshal(o.Payload, &p) != nil || p.Invoice == nil {
			return false, chain.ErrProtocol
		}
		if d.Presentation.Revision != r.Revision {
			var count int
			e = s.Operations.DB.QueryRowContext(ctx, `SELECT count(*) FROM file_references r JOIN file_objects f ON f.id=r.file_object_id WHERE r.business_type=? AND r.business_id=? AND r.business_version=? AND r.tx_id=? AND r.confirmed_at=? AND f.category='COMMERCIAL_INVOICE' AND f.sha256=? AND f.uri=?`, k.Type, k.ID, k.Version, o.TxID, h.Timestamp, p.Invoice.Hash, p.Invoice.URI).Scan(&count)
			if e != nil || count != 1 {
				return false, chain.ErrUnconfirmed
			}
			return true, s.checkFile(ctx, a, invoiceBusinessFile(k, *p.Invoice))
		}
		i = d.Presentation.Invoice
		if i == nil || i.DocumentFile != *p.Invoice {
			return false, chain.ErrUnconfirmed
		}
	}
	if i == nil {
		return false, nil
	}
	b := invoiceBusinessFile(k, i.DocumentFile)
	return true, s.Files.RecordVerifiedBusinessReference(ctx, a.ID, k, o.TxID, func(_ context.Context, owner int64, key files.BusinessKey, tx string) (files.ConfirmedFile, error) {
		if owner != a.ID || key != k || tx != o.TxID {
			return files.ConfirmedFile{}, files.ErrInvalid
		}
		return files.ConfirmedFile{File: b, TxID: tx, ConfirmedAt: h.Timestamp}, nil
	})
}
func RegisterPresentation(r *gin.Engine, auth *accounts.Auth, s PresentationService, origin string) {
	g := r.Group("/api/v1/orders/:id", OriginGuard(origin), RequireAuth(auth))
	for _, spec := range []struct{ path, method, mode string }{
		{"/presentations", "ListLCPresentations", "cursor"}, {"/presentations/eligibility", "GetLCPresentationEligibility", "eligibility"}, {"/presentations/:pid", "GetLCPresentation", ""}, {"/presentations/:pid/history", "GetLCPresentationHistory", "start_revision"}, {"/presentations/:pid/verify-invoice-hash", "VerifyCommercialInvoiceHash", "file_hash"}, {"/presentations/:pid/settlement-eligibility", "GetSettlementEligibility", ""}, {"/settlements", "GetSettlementByOrder", ""}, {"/settlements/:sid", "GetSettlement", ""}, {"/settlements/:sid/verify-hash", "VerifySettlementHash", "hash"}} {
		spec := spec
		g.GET(spec.path, func(c *gin.Context) {
			a, _ := Principal(c)
			if !chain.PresentationReader(a.Username, spec.method) {
				denyRead(c)
				return
			}
			q, ok := presentationQ(c)
			if !ok || !presentationPage(&q, c.Request.URL.RawQuery, spec.mode) {
				invalidRead(c)
				return
			}
			raw, e := s.Queries.PresentationRead(c.Request.Context(), a.Username, spec.method, q)
			if e != nil {
				presentationError(c, e)
				return
			}
			if !json.Valid(raw) {
				readError(c, chain.ErrProtocol)
				return
			}
			c.Data(200, "application/json; charset=utf-8", raw)
		})
	}
	for _, spec := range []struct{ verb, path, method string }{{"POST", "/presentations", "CreateLCPresentation"}, {"PUT", "/presentations/:pid/draft", "UpdateLCPresentationDraft"}, {"POST", "/presentations/:pid/submit", "SubmitLCPresentation"}, {"POST", "/presentations/:pid/withdraw", "WithdrawLCPresentation"}, {"POST", "/presentations/:pid/reject", "RejectLCPresentation"}, {"POST", "/presentations/:pid/approve", "ApproveLCPresentation"}} {
		spec := spec
		g.Handle(spec.verb, spec.path, func(c *gin.Context) {
			a, _ := Principal(c)
			if !chain.AllowedPresentationMethod(a.Username, spec.method) {
				denyRead(c)
				return
			}
			if s.Operations.Gateway == nil || !s.Operations.Gateway.Enabled() {
				writeOperationError(c, chain.ErrWritesDisabled)
				return
			}
			q, ok := presentationQ(c)
			if !ok || c.Request.URL.RawQuery != "" {
				invalidRead(c)
				return
			}
			typ, _, e := mime.ParseMediaType(c.GetHeader("Content-Type"))
			if e != nil || typ != "application/json" {
				c.JSON(415, gin.H{"error": "JSON_REQUIRED"})
				return
			}
			raw, e := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 65536))
			if e != nil {
				var max *http.MaxBytesError
				if errors.As(e, &max) {
					c.JSON(413, gin.H{"error": "REQUEST_TOO_LARGE"})
				} else {
					invalidRead(c)
				}
				return
			}
			ctx := c.Request.Context()
			req, p, e := orderinput.BuildPresentation(spec.method, q.OrderID, q.PresentationID, raw, func(id string) (orderinput.PDF, error) {
				u, e := s.Files.ResolveUpload(ctx, a.ID, id, "COMMERCIAL_INVOICE")
				return orderinput.PDF{Hash: u.Hash, Name: u.Name, URI: u.URI}, e
			})
			if e != nil {
				writeOperationError(c, e)
				return
			}
			o, e := s.Operations.Prepare(ctx, a, chain.Command{Method: spec.method, BusinessID: q.OrderID, RequestID: req, Payload: p})
			if e != nil {
				writeOperationError(c, e)
				return
			}
			if o.Status == "PREPARED" {
				if e = s.preflight(ctx, a, spec.method, q, p); e != nil {
					var b *chain.BusinessError
					if errors.As(e, &b) && b.Code == "ERR_REVISION_CONFLICT" {
						c.JSON(409, gin.H{"error": b.Code, "operation_id": o.ID})
					} else {
						presentationError(c, e)
					}
					return
				}
				o, e = s.Operations.Execute(ctx, a, o.ID)
				if e != nil {
					c.JSON(503, gin.H{"error": "OPERATION_UNAVAILABLE", "operation_id": o.ID})
					return
				}
			}
			code := 200
			if o.Status == "PREPARED" || o.Status == "SUBMITTING" || o.Status == "UNKNOWN" {
				code = 202
			}
			if o.Outcome == "REJECTED" {
				code = 409
			}
			c.JSON(code, operationResult{o, s.ReferenceStatus(ctx, a, o)})
		})
	}
	for _, content := range []bool{true, false} {
		content := content
		path := "/presentations/:pid/invoice/integrity"
		if content {
			path = "/presentations/:pid/invoice/file"
		}
		g.GET(path, func(c *gin.Context) {
			a, _ := Principal(c)
			if !chain.PresentationReader(a.Username, "GetLCPresentation") {
				denyRead(c)
				return
			}
			q, ok := presentationQ(c)
			if !ok || c.Request.URL.RawQuery != "" {
				invalidRead(c)
				return
			}
			ctx := c.Request.Context()
			d, e := s.detail(ctx, a, q)
			if e != nil {
				presentationError(c, e)
				return
			}
			b, e := s.invoiceFile(d)
			if e != nil {
				presentationError(c, e)
				return
			}
			lookup := fileLookup(a, b)
			if content {
				e = s.Files.WithBusinessContent(ctx, a.ID, b.Key, lookup, func(f files.BusinessFile, v []byte) error {
					disp := mime.FormatMediaType("attachment", map[string]string{"filename": f.Name})
					if disp == "" {
						return files.ErrIntegrity
					}
					c.Header("Content-Disposition", disp)
					c.Header("Content-Length", strconv.Itoa(len(v)))
					c.Header("Content-Security-Policy", "sandbox; default-src 'none'")
					c.Header("Accept-Ranges", "none")
					c.Data(200, "application/pdf", v)
					return nil
				})
				if e != nil {
					presentationError(c, e)
				}
				return
			}
			v, e := s.Files.InspectBusiness(ctx, a.ID, b.Key, lookup)
			if e != nil {
				presentationError(c, e)
				return
			}
			c.JSON(200, v)
		})
	}
}
