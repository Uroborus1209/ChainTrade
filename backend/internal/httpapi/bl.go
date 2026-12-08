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

type BLQueries interface {
	BLRead(context.Context, string, string, chain.BLQuery) (json.RawMessage, error)
}
type BLService struct {
	LC         LCService
	Queries    BLQueries
	Operations operations.Store
}

func blFile(k files.BusinessKey, f chain.DocumentFile) files.BusinessFile {
	return files.BusinessFile{Key: k, Category: "BILL_OF_LADING", Name: f.Name, Hash: f.Hash, URI: f.URI}
}
func (s BLService) version(ctx context.Context, a accounts.Account, q chain.BLQuery) (chain.BLVersion, error) {
	raw, e := s.Queries.BLRead(ctx, a.Username, "GetBLVersion", q)
	if e != nil {
		return chain.BLVersion{}, e
	}
	return chain.ParseBLVersion(raw, q)
}
func (s BLService) amendment(ctx context.Context, a accounts.Account, q chain.BLQuery) (chain.BLAmendment, error) {
	raw, e := s.Queries.BLRead(ctx, a.Username, "GetBLAmendment", q)
	if e != nil {
		return chain.BLAmendment{}, e
	}
	return chain.ParseBLAmendment(raw, q)
}
func (s BLService) ReferenceStatus(ctx context.Context, a accounts.Account, o operations.Operation) string {
	if !chain.IsBLMethod(o.Method) {
		return s.LC.ReferenceStatus(ctx, a, o)
	}
	if o.Outcome != "SUCCESS" {
		return "NOT_CONFIRMED"
	}
	switch o.Method {
	case "CreateBLDraft", "UpdateBLDraft", "IssueBL", "ProposeBLAmendment", "ApproveBLAmendment":
		if s.record(ctx, a, o) != nil {
			return "PENDING_RECONCILIATION"
		}
		return "RECORDED"
	default:
		return "NOT_REQUIRED"
	}
}
func (s BLService) record(ctx context.Context, a accounts.Account, o operations.Operation) error {
	if o.AccountID != a.ID || o.IdentityID != a.IdentityID || s.Operations.Gateway == nil {
		return files.ErrInvalid
	}
	var r chain.BLResult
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
	q := chain.BLQuery{OrderID: r.OrderID, BLID: r.BLID, Version: r.Version, AmendmentID: r.AmendmentID, StartRevision: r.Revision, Limit: 1}
	raw, e := s.Queries.BLRead(ctx, a.Username, "GetBLHistory", q)
	if e != nil {
		return e
	}
	var h struct {
		Items []chain.BLEvent `json:"items"`
	}
	if json.Unmarshal(raw, &h) != nil || len(h.Items) != 1 || h.Items[0].TxID != o.TxID || h.Items[0].Revision != r.Revision {
		return chain.ErrUnconfirmed
	}
	k := files.BusinessKey{Type: "BL_VERSION", ID: r.BLID, Version: r.Version}
	var f chain.DocumentFile
	switch o.Method {
	case "CreateBLDraft", "UpdateBLDraft":
		k = files.BusinessKey{Type: "BL_DRAFT", ID: r.BLID, Version: r.Revision}
		if json.Unmarshal(o.Payload, &f) != nil {
			return chain.ErrProtocol
		}
	case "ProposeBLAmendment":
		k = files.BusinessKey{Type: "BL_AMENDMENT", ID: r.AmendmentID, Version: r.AmendmentRevision}
		if json.Unmarshal(o.Payload, &f) != nil {
			return chain.ErrProtocol
		}
	default:
		v, e := s.version(ctx, a, q)
		if e != nil {
			return e
		}
		if v.TxID != o.TxID {
			return chain.ErrUnconfirmed
		}
		f = v.DocumentFile
	}
	return s.LC.Documents.Orders.Files.RecordVerifiedBusinessReference(ctx, a.ID, k, o.TxID, func(_ context.Context, owner int64, key files.BusinessKey, tx string) (files.ConfirmedFile, error) {
		if owner != a.ID || key != k || tx != o.TxID {
			return files.ConfirmedFile{}, files.ErrInvalid
		}
		return files.ConfirmedFile{File: blFile(k, f), TxID: tx, ConfirmedAt: h.Items[0].At}, nil
	})
}
func blGuard(c *gin.Context) {
	a, ok := Principal(c)
	if !ok || !chain.BLReader(a.Username) {
		c.Abort()
		denyRead(c)
		return
	}
	for _, k := range []string{"id", "bid", "amid", "tid", "sid"} {
		if v := c.Param(k); v != "" && !readID.MatchString(v) {
			c.Abort()
			invalidRead(c)
			return
		}
	}
	c.Next()
}
func blQuery(c *gin.Context) chain.BLQuery {
	return chain.BLQuery{OrderID: c.Param("id"), BLID: c.Param("bid"), AmendmentID: c.Param("amid"), TransferID: c.Param("tid"), SurrenderID: c.Param("sid")}
}
func blReadError(c *gin.Context, e error) {
	var b *chain.BusinessError
	if errors.As(e, &b) {
		switch b.Code {
		case "ERR_BL_NOT_FOUND", "ERR_BL_AMENDMENT_NOT_FOUND", "ERR_BL_TRANSFER_NOT_FOUND", "ERR_BL_SURRENDER_NOT_FOUND":
			c.JSON(404, gin.H{"error": b.Code})
			return
		}
	}
	orderFileError(c, e)
}
func RegisterBL(r *gin.Engine, auth *accounts.Auth, s BLService, origin string) {
	g := r.Group("/api/v1/orders/:id", OriginGuard(origin), RequireAuth(auth), blGuard)
	for _, spec := range []struct {
		path, method, page string
		version            bool
		hash               string
	}{
		{"/bl/:bid/transfers", "ListBLTransfers", "cursor", false, ""}, {"/bl/:bid/transfers/:tid", "GetBLTransfer", "", false, ""}, {"/bl/:bid/surrenders", "ListBLSurrenders", "cursor", false, ""}, {"/bl/:bid/surrenders/:sid", "GetBLSurrender", "", false, ""}, {"/bl-drafts", "ListBLDrafts", "cursor", false, ""}, {"/bl", "GetBLByOrder", "", false, ""}, {"/bl/:bid", "GetBL", "", false, ""}, {"/bl/:bid/versions", "ListBLVersions", "start_version", false, ""}, {"/bl/:bid/versions/:version", "GetBLVersion", "", true, ""}, {"/bl/:bid/amendments", "ListBLAmendments", "cursor", false, ""}, {"/bl/:bid/amendments/:amid", "GetBLAmendment", "", false, ""}, {"/bl/:bid/history", "GetBLHistory", "start_revision", false, ""}, {"/bl/:bid/versions/:version/verify-file-hash", "VerifyBLFileHash", "", true, "file_hash"}, {"/bl/:bid/versions/:version/verify-data-hash", "VerifyBLVersionHash", "", true, "data_hash"}} {
		spec := spec
		g.GET(spec.path, func(c *gin.Context) {
			a, _ := Principal(c)
			q := blQuery(c)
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
			raw, e := s.Queries.BLRead(c.Request.Context(), a.Username, spec.method, q)
			if e != nil {
				blReadError(c, e)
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
	}{{"/bl/:bid/versions/:version/file", true}, {"/bl/:bid/versions/:version/integrity", false}} {
		spec := spec
		g.GET(spec.path, func(c *gin.Context) {
			a, _ := Principal(c)
			q := blQuery(c)
			v, ok := pathNumber(c.Param("version"), 1)
			if !ok || c.Request.URL.RawQuery != "" {
				invalidRead(c)
				return
			}
			q.Version = v
			k := files.BusinessKey{Type: "BL_VERSION", ID: q.BLID, Version: v}
			lookup := func(ctx context.Context, owner int64, key files.BusinessKey) (files.BusinessFile, error) {
				if owner != a.ID || key != k {
					return files.BusinessFile{}, files.ErrInvalid
				}
				rec, e := s.version(ctx, a, q)
				if e != nil {
					return files.BusinessFile{}, e
				}
				return blFile(k, rec.DocumentFile), nil
			}
			if spec.content {
				e := s.LC.Documents.Orders.Files.WithBusinessContent(c.Request.Context(), a.ID, k, lookup, func(f files.BusinessFile, b []byte) error {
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
					blReadError(c, e)
				}
				return
			}
			iv, e := s.LC.Documents.Orders.Files.InspectBusiness(c.Request.Context(), a.ID, k, lookup)
			if e != nil {
				blReadError(c, e)
				return
			}
			c.JSON(200, iv)
		})
	}
	for _, spec := range []struct{ verb, path, method string }{{"POST", "/bl/:bid/transfers", "ProposeBLTransfer"}, {"POST", "/bl/:bid/transfers/:tid/accept", "AcceptBLTransfer"}, {"POST", "/bl/:bid/transfers/:tid/reject", "RejectBLTransfer"}, {"POST", "/bl/:bid/transfers/:tid/withdraw", "WithdrawBLTransfer"}, {"POST", "/bl/:bid/surrenders", "RequestBLSurrender"}, {"POST", "/bl/:bid/surrenders/:sid/approve", "ApproveBLSurrender"}, {"POST", "/bl/:bid/surrenders/:sid/reject", "RejectBLSurrender"}, {"POST", "/bl/:bid/surrenders/:sid/withdraw", "WithdrawBLSurrender"}, {"POST", "/bl-drafts", "CreateBLDraft"}, {"PUT", "/bl/:bid/draft", "UpdateBLDraft"}, {"POST", "/bl/:bid/withdraw", "WithdrawBLDraft"}, {"POST", "/bl/:bid/issue", "IssueBL"}, {"POST", "/bl/:bid/accept", "AcceptBL"}, {"POST", "/bl/:bid/object", "ObjectBL"}, {"POST", "/bl/:bid/amendments", "ProposeBLAmendment"}, {"POST", "/bl/:bid/amendments/:amid/approve", "ApproveBLAmendment"}, {"POST", "/bl/:bid/amendments/:amid/reject", "RejectBLAmendment"}} {
		spec := spec
		g.Handle(spec.verb, spec.path, func(c *gin.Context) {
			a, _ := Principal(c)
			if !chain.AllowedBLMethod(a.Username, spec.method) {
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
			q := blQuery(c)
			appID := q.AmendmentID
			if q.TransferID != "" {
				appID = q.TransferID
			}
			if q.SurrenderID != "" {
				appID = q.SurrenderID
			}
			req, p, e := orderinput.BuildBL(spec.method, q.OrderID, q.BLID, appID, raw, func(id string) (orderinput.PDF, error) {
				u, e := s.LC.Documents.Orders.Files.ResolveUpload(ctx, a.ID, id, "BILL_OF_LADING")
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
				if spec.method == "IssueBL" || spec.method == "ApproveBLAmendment" {
					var k files.BusinessKey
					var f chain.DocumentFile
					if spec.method == "IssueBL" {
						raw, e := s.Queries.BLRead(ctx, a.Username, "GetBL", q)
						if e != nil {
							blReadError(c, e)
							return
						}
						master, d, e := chain.ParseBLDraft(raw, q)
						if e != nil {
							blReadError(c, e)
							return
						}
						var exp struct {
							Revision int64 `json:"expected_revision"`
						}
						if json.Unmarshal(p, &exp) != nil || exp.Revision != master.Revision {
							c.JSON(409, gin.H{"error": "ERR_REVISION_CONFLICT"})
							return
						}
						k = files.BusinessKey{Type: "BL_DRAFT", ID: q.BLID, Version: master.Revision}
						f = d.DocumentFile
					} else {
						am, e := s.amendment(ctx, a, q)
						if e != nil {
							blReadError(c, e)
							return
						}
						k = files.BusinessKey{Type: "BL_AMENDMENT", ID: am.ID, Version: am.Revision}
						f = am.File
					}
					iv, e := s.LC.Documents.Orders.Files.InspectBusiness(ctx, a.ID, k, func(_ context.Context, owner int64, key files.BusinessKey) (files.BusinessFile, error) {
						if owner != a.ID || key != k {
							return files.BusinessFile{}, files.ErrInvalid
						}
						return blFile(k, f), nil
					})
					if e != nil {
						blReadError(c, e)
						return
					}
					if iv.Status != "MATCH" {
						blReadError(c, files.ErrIntegrity)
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
