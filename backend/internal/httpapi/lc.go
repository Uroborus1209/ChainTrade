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

type LCQueries interface {
	LCRead(context.Context, string, string, chain.LCQuery) (json.RawMessage, error)
}
type LCService struct {
	Documents  DocumentService
	Queries    LCQueries
	Operations operations.Store
}

func lcFile(k files.BusinessKey, f chain.DocumentFile) files.BusinessFile {
	return files.BusinessFile{Key: k, Category: "LETTER_OF_CREDIT", Name: f.Name, Hash: f.Hash, URI: f.URI}
}
func (s LCService) version(ctx context.Context, a accounts.Account, q chain.LCQuery) (chain.LCVersion, error) {
	raw, e := s.Queries.LCRead(ctx, a.Username, "GetLCVersion", q)
	if e != nil {
		return chain.LCVersion{}, e
	}
	return chain.ParseLCVersion(raw, q)
}
func (s LCService) amendment(ctx context.Context, a accounts.Account, q chain.LCQuery) (chain.LCAmendment, error) {
	raw, e := s.Queries.LCRead(ctx, a.Username, "GetLCAmendment", q)
	if e != nil {
		return chain.LCAmendment{}, e
	}
	return chain.ParseLCAmendment(raw, q)
}
func (s LCService) ReferenceStatus(ctx context.Context, a accounts.Account, o operations.Operation) string {
	if !chain.IsLCMethod(o.Method) {
		return s.Documents.ReferenceStatus(ctx, a, o)
	}
	if o.Outcome != "SUCCESS" {
		return "NOT_CONFIRMED"
	}
	switch o.Method {
	case "ApproveLCApplication", "ApproveLCAmendment", "AcceptLCAmendment":
		if s.record(ctx, a, o) != nil {
			return "PENDING_RECONCILIATION"
		}
		return "RECORDED"
	default:
		return "NOT_REQUIRED"
	}
}
func (s LCService) record(ctx context.Context, a accounts.Account, o operations.Operation) error {
	if o.AccountID != a.ID || o.IdentityID != a.IdentityID || s.Operations.Gateway == nil {
		return files.ErrInvalid
	}
	var r chain.LCResult
	if json.Unmarshal(o.Result, &r) != nil || r.TxID != o.TxID || r.RequestID != o.RequestID || r.OrderID != o.BusinessID {
		return chain.ErrProtocol
	}
	cmd := chain.Command{Method: o.Method, BusinessID: o.BusinessID, RequestID: o.RequestID, Payload: o.Payload}
	ev, e := s.Operations.Gateway.Verify(ctx, a.Username, o.TxID, cmd)
	if e != nil {
		return e
	}
	if ev.Outcome != "SUCCESS" || ev.TxID != o.TxID || !config.EqualJSON(ev.Result, o.Result) {
		return chain.ErrUnconfirmed
	}
	q := chain.LCQuery{OrderID: r.OrderID, LCID: r.LCID, Version: r.LCVersion, AmendmentID: r.AmendmentID, StartRevision: r.LCRevision, Limit: 1}
	raw, e := s.Queries.LCRead(ctx, a.Username, "GetLCHistory", q)
	if e != nil {
		return e
	}
	var h struct {
		Items []chain.LCEvent `json:"items"`
	}
	if json.Unmarshal(raw, &h) != nil || len(h.Items) != 1 || h.Items[0].TxID != o.TxID || h.Items[0].Revision != r.LCRevision {
		return chain.ErrUnconfirmed
	}
	k := files.BusinessKey{Type: "LC_VERSION", ID: r.LCID, Version: r.LCVersion}
	var f chain.DocumentFile
	if o.Method == "ApproveLCAmendment" {
		am, e := s.amendment(ctx, a, q)
		if e != nil {
			return e
		}
		k = files.BusinessKey{Type: "LC_AMENDMENT", ID: r.AmendmentID, Version: r.AmendmentRevision}
		f = am.File
	} else {
		v, e := s.version(ctx, a, q)
		if e != nil {
			return e
		}
		if v.TxID != o.TxID {
			return chain.ErrUnconfirmed
		}
		f = v.DocumentFile
	}
	return s.Documents.Orders.Files.RecordVerifiedBusinessReference(ctx, a.ID, k, o.TxID, func(_ context.Context, owner int64, key files.BusinessKey, tx string) (files.ConfirmedFile, error) {
		if owner != a.ID || key != k || tx != o.TxID {
			return files.ConfirmedFile{}, files.ErrInvalid
		}
		return files.ConfirmedFile{File: lcFile(k, f), TxID: tx, ConfirmedAt: h.Items[0].At}, nil
	})
}
func lcGuard(c *gin.Context) {
	a, ok := Principal(c)
	if !ok || !chain.LCReader(a.Username) {
		c.Abort()
		denyRead(c)
		return
	}
	for _, k := range []string{"id", "aid", "lcid", "amid"} {
		if v := c.Param(k); v != "" && !readID.MatchString(v) {
			c.Abort()
			invalidRead(c)
			return
		}
	}
	c.Next()
}
func lcQuery(c *gin.Context) chain.LCQuery {
	return chain.LCQuery{OrderID: c.Param("id"), ApplicationID: c.Param("aid"), LCID: c.Param("lcid"), AmendmentID: c.Param("amid")}
}
func lcReadError(c *gin.Context, e error) {
	var b *chain.BusinessError
	if errors.As(e, &b) {
		switch b.Code {
		case "ERR_LC_NOT_FOUND", "ERR_LC_APPLICATION_NOT_FOUND", "ERR_LC_AMENDMENT_NOT_FOUND":
			c.JSON(404, gin.H{"error": b.Code})
			return
		}
	}
	orderFileError(c, e)
}
func RegisterLC(r *gin.Engine, auth *accounts.Auth, s LCService, origin string) {
	g := r.Group("/api/v1/orders/:id", OriginGuard(origin), RequireAuth(auth), lcGuard)
	for _, spec := range []struct {
		path, method, page string
		version            bool
		hash               string
	}{
		{"/lc-applications", "ListLCApplications", "cursor", false, ""}, {"/lc-applications/:aid", "GetLCApplication", "", false, ""}, {"/lc-applications/:aid/history", "GetLCApplicationHistory", "start_revision", false, ""}, {"/lc", "GetLCByOrder", "", false, ""}, {"/lc/:lcid", "GetLC", "", false, ""}, {"/lc/:lcid/versions", "ListLCVersions", "start_version", false, ""}, {"/lc/:lcid/versions/:version", "GetLCVersion", "", true, ""}, {"/lc/:lcid/amendments", "ListLCAmendments", "cursor", false, ""}, {"/lc/:lcid/amendments/:amid", "GetLCAmendment", "", false, ""}, {"/lc/:lcid/history", "GetLCHistory", "start_revision", false, ""}, {"/lc/:lcid/versions/:version/verify-file-hash", "VerifyLCFileHash", "", true, "file_hash"}, {"/lc/:lcid/versions/:version/verify-data-hash", "VerifyLCVersionHash", "", true, "data_hash"}} {
		spec := spec
		g.GET(spec.path, func(c *gin.Context) {
			a, _ := Principal(c)
			q := lcQuery(c)
			if spec.version {
				v, ok := pathNumber(c.Param("version"), 1)
				if !ok {
					invalidRead(c)
					return
				}
				q.Version = v
			}
			rawq := c.Request.URL.RawQuery
			if spec.page == "cursor" {
				p, e := url.ParseQuery(rawq)
				if e != nil || len(rawq) > 256 {
					invalidRead(c)
					return
				}
				for k, v := range p {
					if (k != "cursor" && k != "limit") || len(v) != 1 {
						invalidRead(c)
						return
					}
				}
				q.Cursor = p.Get("cursor")
				if q.Cursor != "" && !readID.MatchString(q.Cursor) {
					invalidRead(c)
					return
				}
				q.Limit = 20
				if p.Has("limit") {
					n, ok := pathNumber(p.Get("limit"), 1)
					if !ok || n > 100 {
						invalidRead(c)
						return
					}
					q.Limit = n
				}
			} else if spec.page != "" {
				start, n, ok := pageQuery(rawq, spec.page)
				if !ok {
					invalidRead(c)
					return
				}
				q.Limit = int64(n)
				if spec.page == "start_version" {
					q.StartVersion = start
				} else {
					q.StartRevision = start
				}
			} else if spec.hash != "" {
				p, e := url.ParseQuery(rawq)
				h := p.Get(spec.hash)
				if e != nil || len(p) != 1 || len(p[spec.hash]) != 1 || len(h) != 64 {
					invalidRead(c)
					return
				}
				for _, x := range h {
					if !((x >= '0' && x <= '9') || (x >= 'a' && x <= 'f')) {
						invalidRead(c)
						return
					}
				}
				if spec.hash == "file_hash" {
					q.FileHash = h
				} else {
					q.DataHash = h
				}
			} else if rawq != "" {
				invalidRead(c)
				return
			}
			raw, e := s.Queries.LCRead(c.Request.Context(), a.Username, spec.method, q)
			if e != nil {
				lcReadError(c, e)
				return
			}
			if !json.Valid(raw) {
				readError(c, chain.ErrProtocol)
				return
			}
			c.Data(200, "application/json; charset=utf-8", raw)
		})
	}
	for _, spec := range []struct {
		path    string
		content bool
	}{{"/lc/:lcid/versions/:version/file", true}, {"/lc/:lcid/versions/:version/integrity", false}} {
		spec := spec
		g.GET(spec.path, func(c *gin.Context) {
			a, _ := Principal(c)
			q := lcQuery(c)
			v, ok := pathNumber(c.Param("version"), 1)
			if !ok || c.Request.URL.RawQuery != "" {
				invalidRead(c)
				return
			}
			q.Version = v
			k := files.BusinessKey{Type: "LC_VERSION", ID: q.LCID, Version: v}
			lookup := func(ctx context.Context, owner int64, key files.BusinessKey) (files.BusinessFile, error) {
				if owner != a.ID || key != k {
					return files.BusinessFile{}, files.ErrInvalid
				}
				rec, e := s.version(ctx, a, q)
				if e != nil {
					return files.BusinessFile{}, e
				}
				return lcFile(k, rec.DocumentFile), nil
			}
			if spec.content {
				e := s.Documents.Orders.Files.WithBusinessContent(c.Request.Context(), a.ID, k, lookup, func(f files.BusinessFile, b []byte) error {
					disp := mime.FormatMediaType("attachment", map[string]string{"filename": f.Name})
					if disp == "" {
						return files.ErrIntegrity
					}
					c.Header("Content-Disposition", disp)
					c.Header("Content-Length", strconv.Itoa(len(b)))
					c.Header("Content-Security-Policy", "sandbox; default-src 'none'")
					c.Header("Accept-Ranges", "none")
					c.Data(200, "application/pdf", b)
					return nil
				})
				if e != nil {
					lcReadError(c, e)
				}
				return
			}
			iv, e := s.Documents.Orders.Files.InspectBusiness(c.Request.Context(), a.ID, k, lookup)
			if e != nil {
				lcReadError(c, e)
				return
			}
			c.JSON(200, iv)
		})
	}
	for _, spec := range []struct{ verb, path, method string }{{"POST", "/lc-applications", "CreateLCApplication"}, {"PUT", "/lc-applications/:aid/draft", "UpdateLCApplicationDraft"}, {"POST", "/lc-applications/:aid/submit", "SubmitLCApplication"}, {"POST", "/lc-applications/:aid/withdraw", "WithdrawLCApplication"}, {"POST", "/lc-applications/:aid/approve", "ApproveLCApplication"}, {"POST", "/lc-applications/:aid/reject", "RejectLCApplication"}, {"POST", "/lc/:lcid/accept", "AcceptLC"}, {"POST", "/lc/:lcid/object", "ObjectLC"}, {"POST", "/lc/:lcid/amendments", "ProposeLCAmendment"}, {"POST", "/lc/:lcid/amendments/:amid/approve", "ApproveLCAmendment"}, {"POST", "/lc/:lcid/amendments/:amid/reject", "RejectLCAmendment"}, {"POST", "/lc/:lcid/amendments/:amid/accept", "AcceptLCAmendment"}, {"POST", "/lc/:lcid/amendments/:amid/beneficiary-reject", "RejectLCAmendmentByBeneficiary"}} {
		spec := spec
		g.Handle(spec.verb, spec.path, func(c *gin.Context) {
			a, _ := Principal(c)
			if !chain.AllowedLCMethod(a.Username, spec.method) {
				denyRead(c)
				return
			}
			if s.Operations.Gateway == nil || !s.Operations.Gateway.Enabled() {
				writeOperationError(c, chain.ErrWritesDisabled)
				return
			}
			if c.Request.URL.RawQuery != "" {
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
			q := lcQuery(c)
			req, p, e := orderinput.BuildLC(spec.method, q.OrderID, q.ApplicationID, q.LCID, q.AmendmentID, raw, func(id string) (orderinput.PDF, error) {
				u, e := s.Documents.Orders.Files.ResolveUpload(ctx, a.ID, id, "LETTER_OF_CREDIT")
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
				if spec.method == "AcceptLCAmendment" {
					am, e := s.amendment(ctx, a, q)
					if e != nil {
						lcReadError(c, e)
						return
					}
					k := files.BusinessKey{Type: "LC_AMENDMENT", ID: am.ID, Version: am.Revision}
					iv, e := s.Documents.Orders.Files.InspectBusiness(ctx, a.ID, k, func(_ context.Context, owner int64, key files.BusinessKey) (files.BusinessFile, error) {
						if owner != a.ID || key != k {
							return files.BusinessFile{}, files.ErrInvalid
						}
						return lcFile(k, am.File), nil
					})
					if e != nil {
						lcReadError(c, e)
						return
					}
					if iv.Status != "MATCH" {
						lcReadError(c, files.ErrIntegrity)
						return
					}
				}
				o, e = s.Operations.Execute(ctx, a, o.ID)
				if e != nil {
					c.JSON(503, gin.H{"error": "OPERATION_UNAVAILABLE", "operation_id": o.ID})
					return
				}
			}
			ref := s.ReferenceStatus(ctx, a, o)
			code := 200
			if o.Status == "PREPARED" || o.Status == "SUBMITTING" || o.Status == "UNKNOWN" {
				code = 202
			}
			if o.Outcome == "REJECTED" {
				code = 409
			}
			c.JSON(code, operationResult{o, ref})
		})
	}
}
