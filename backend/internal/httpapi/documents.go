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

type DocumentQueries interface {
	Document(context.Context, string, string, string) (json.RawMessage, error)
	DocumentList(context.Context, string, string, string, int) (json.RawMessage, error)
	DocumentVersion(context.Context, string, string, string, int64) (json.RawMessage, error)
	DocumentPages(context.Context, string, string, string, int64, int, bool) (json.RawMessage, error)
	DocumentHash(context.Context, string, string, string, int64, string) (json.RawMessage, error)
	DocumentEvent(context.Context, string, string, chain.Command, chain.DocumentResult) (chain.DocumentEvent, error)
}
type DocumentService struct {
	Orders     OrderService
	Queries    DocumentQueries
	Operations operations.Store
}

func (s DocumentService) detail(ctx context.Context, a accounts.Account, order, id string) (json.RawMessage, chain.DocumentDetail, error) {
	raw, e := s.Queries.Document(ctx, a.Username, order, id)
	if e != nil {
		return nil, chain.DocumentDetail{}, e
	}
	d, e := chain.ParseTradeDocument(raw, order, id)
	return raw, d, e
}
func docFile(f chain.DocumentFile, k files.BusinessKey) files.BusinessFile {
	return files.BusinessFile{Key: k, Category: "CONTRACT", Name: f.Name, Hash: f.Hash, URI: f.URI}
}
func (s DocumentService) version(ctx context.Context, a accounts.Account, order, id string, v int64) (json.RawMessage, chain.DocumentVersion, error) {
	var rec chain.DocumentVersion
	_, d, e := s.detail(ctx, a, order, id)
	if e != nil {
		return nil, rec, e
	}
	raw, e := s.Queries.DocumentVersion(ctx, a.Username, order, id, v)
	if e != nil {
		return nil, rec, e
	}
	if json.Unmarshal(raw, &rec) != nil || rec.ID != id || rec.Version != v || v > d.Document.LatestVersion {
		return nil, rec, chain.ErrProtocol
	}
	return raw, rec, nil
}
func (s DocumentService) inspect(ctx context.Context, a accounts.Account, k files.BusinessKey, f chain.DocumentFile) error {
	v, e := s.Orders.Files.InspectBusiness(ctx, a.ID, k, func(_ context.Context, owner int64, key files.BusinessKey) (files.BusinessFile, error) {
		if owner != a.ID || key != k {
			return files.BusinessFile{}, files.ErrInvalid
		}
		return docFile(f, k), nil
	})
	if e != nil {
		return e
	}
	if v.Status == "MISSING" {
		return files.ErrMissing
	}
	if v.Status != "MATCH" {
		return files.ErrIntegrity
	}
	return nil
}
func (s DocumentService) ReferenceStatus(ctx context.Context, a accounts.Account, o operations.Operation) string {
	if !chain.IsDocumentMethod(o.Method) {
		return s.Orders.ReferenceStatus(ctx, a, o)
	}
	if o.Outcome != "SUCCESS" {
		return "NOT_CONFIRMED"
	}
	if e := s.recordReference(ctx, a, o); e != nil {
		return "PENDING_RECONCILIATION"
	}
	return "RECORDED"
}
func (s DocumentService) recordReference(ctx context.Context, a accounts.Account, o operations.Operation) error {
	if o.AccountID != a.ID || o.IdentityID != a.IdentityID || s.Operations.Gateway == nil {
		return files.ErrInvalid
	}
	var r chain.DocumentResult
	if json.Unmarshal(o.Result, &r) != nil || r.OrderID != o.BusinessID || r.RequestID != o.RequestID || r.TxID != o.TxID || r.Version < 1 || r.Revision < 1 {
		return chain.ErrProtocol
	}
	cmd := chain.Command{Method: o.Method, BusinessID: o.BusinessID, RequestID: o.RequestID, Payload: o.Payload}
	ev, e := s.Operations.Gateway.Verify(ctx, a.Username, o.TxID, cmd)
	if e != nil {
		return e
	}
	if ev.TxID != o.TxID || ev.Outcome != "SUCCESS" || !config.EqualJSON(ev.Result, o.Result) {
		return chain.ErrUnconfirmed
	}
	h, e := s.Queries.DocumentEvent(ctx, a.Username, a.IdentityID, cmd, r)
	if e != nil {
		return e
	}
	k := files.BusinessKey{Type: "TRADE_DOCUMENT_REVISION", ID: r.DocumentID, Version: r.Revision}
	if o.Method == "ApproveDocument" {
		k = files.BusinessKey{Type: "TRADE_DOCUMENT", ID: r.DocumentID, Version: r.Version}
	}
	return s.Orders.Files.RecordVerifiedBusinessReference(ctx, a.ID, k, o.TxID, func(_ context.Context, owner int64, key files.BusinessKey, tx string) (files.ConfirmedFile, error) {
		if owner != a.ID || key != k || tx != o.TxID {
			return files.ConfirmedFile{}, files.ErrInvalid
		}
		return files.ConfirmedFile{File: docFile(h.File, k), TxID: tx, ConfirmedAt: h.At}, nil
	})
}
func docReadError(c *gin.Context, e error) {
	var b *chain.BusinessError
	if errors.As(e, &b) && (b.Code == "ERR_PERMISSION_DENIED" || b.Code == "ERR_DOCUMENT_NOT_FOUND") {
		c.JSON(404, gin.H{"error": "ERR_DOCUMENT_NOT_FOUND"})
		return
	}
	orderFileError(c, e)
}
func docGuard(c *gin.Context) {
	a, ok := Principal(c)
	if !ok || !tradeReader(a) {
		c.Abort()
		denyRead(c)
		return
	}
	if !readID.MatchString(c.Param("id")) || (c.Param("did") != "" && !readID.MatchString(c.Param("did"))) {
		c.Abort()
		invalidRead(c)
		return
	}
	c.Next()
}
func RegisterDocuments(r *gin.Engine, auth *accounts.Auth, s DocumentService, origin string) {
	g := r.Group("/api/v1/orders/:id/documents", OriginGuard(origin), RequireAuth(auth), docGuard)
	g.GET("", func(c *gin.Context) {
		a, _ := Principal(c)
		q, e := url.ParseQuery(c.Request.URL.RawQuery)
		if e != nil || len(c.Request.URL.RawQuery) > 256 {
			invalidRead(c)
			return
		}
		for k, v := range q {
			if (k != "cursor" && k != "limit") || len(v) != 1 {
				invalidRead(c)
				return
			}
		}
		n := int64(20)
		if q.Has("limit") {
			var ok bool
			n, ok = pathNumber(q.Get("limit"), 1)
			if !ok || n > 100 {
				invalidRead(c)
				return
			}
		}
		cursor := q.Get("cursor")
		if cursor != "" && !readID.MatchString(cursor) {
			invalidRead(c)
			return
		}
		raw, e := s.Queries.DocumentList(c.Request.Context(), a.Username, c.Param("id"), cursor, int(n))
		if e != nil {
			docReadError(c, e)
			return
		}
		var p struct {
			OrderID string            `json:"order_id"`
			Items   []json.RawMessage `json:"items"`
			More    bool              `json:"has_more"`
			Next    string            `json:"next_cursor"`
		}
		if json.Unmarshal(raw, &p) != nil || p.OrderID != c.Param("id") || len(p.Items) > int(n) || (p.More && (p.Next == "" || p.Next == cursor || !readID.MatchString(p.Next))) || (!p.More && p.Next != "") {
			readError(c, chain.ErrProtocol)
			return
		}
		items := []json.RawMessage{}
		for _, raw := range p.Items {
			var d chain.DocumentDetail
			if json.Unmarshal(raw, &d) != nil || d.Document.OrderID != p.OrderID || !readID.MatchString(d.Document.ID) || d.Document.Type == "" {
				readError(c, chain.ErrProtocol)
				return
			}
			if d.Document.Type == "TRADE_CONTRACT" {
				items = append(items, raw)
			}
		}
		c.JSON(200, gin.H{"order_id": p.OrderID, "items": items, "has_more": p.More, "next_cursor": p.Next})
	})
	g.GET("/:did", func(c *gin.Context) {
		if c.Request.URL.RawQuery != "" {
			invalidRead(c)
			return
		}
		a, _ := Principal(c)
		raw, _, e := s.detail(c.Request.Context(), a, c.Param("id"), c.Param("did"))
		if e != nil {
			docReadError(c, e)
			return
		}
		c.Data(200, "application/json; charset=utf-8", raw)
	})
	for _, spec := range []struct {
		path, key string
		history   bool
	}{{"/:did/versions", "start_version", false}, {"/:did/history", "start_revision", true}} {
		spec := spec
		g.GET(spec.path, func(c *gin.Context) {
			start, n, ok := pageQuery(c.Request.URL.RawQuery, spec.key)
			if !ok {
				invalidRead(c)
				return
			}
			a, _ := Principal(c)
			_, _, e := s.detail(c.Request.Context(), a, c.Param("id"), c.Param("did"))
			if e != nil {
				docReadError(c, e)
				return
			}
			raw, e := s.Queries.DocumentPages(c.Request.Context(), a.Username, c.Param("id"), c.Param("did"), start, n, spec.history)
			if e != nil {
				docReadError(c, e)
				return
			}
			readObject(c, raw, "document_id", c.Param("did"))
		})
	}
	g.GET("/:did/versions/:version", func(c *gin.Context) {
		v, ok := pathNumber(c.Param("version"), 1)
		if !ok || c.Request.URL.RawQuery != "" {
			invalidRead(c)
			return
		}
		a, _ := Principal(c)
		raw, _, e := s.version(c.Request.Context(), a, c.Param("id"), c.Param("did"), v)
		if e != nil {
			docReadError(c, e)
			return
		}
		c.Data(200, "application/json; charset=utf-8", raw)
	})
	for _, spec := range []struct {
		path    string
		content bool
	}{{"/:did/versions/:version/file", true}, {"/:did/versions/:version/integrity", false}} {
		spec := spec
		g.GET(spec.path, func(c *gin.Context) {
			v, ok := pathNumber(c.Param("version"), 1)
			if !ok || c.Request.URL.RawQuery != "" {
				invalidRead(c)
				return
			}
			a, _ := Principal(c)
			ctx := c.Request.Context()
			order, id := c.Param("id"), c.Param("did")
			k := files.BusinessKey{Type: "TRADE_DOCUMENT", ID: id, Version: v}
			lookup := func(ctx context.Context, owner int64, key files.BusinessKey) (files.BusinessFile, error) {
				if owner != a.ID || key != k {
					return files.BusinessFile{}, files.ErrInvalid
				}
				_, rec, e := s.version(ctx, a, order, id, v)
				if e != nil {
					return files.BusinessFile{}, e
				}
				return docFile(rec.DocumentFile, k), nil
			}
			if spec.content {
				e := s.Orders.Files.WithBusinessContent(ctx, a.ID, k, lookup, func(f files.BusinessFile, b []byte) error {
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
					docReadError(c, e)
				}
				return
			}
			iv, e := s.Orders.Files.InspectBusiness(ctx, a.ID, k, lookup)
			if e != nil {
				docReadError(c, e)
				return
			}
			if iv.Status == "MATCH" || iv.Status == "MISMATCH" && iv.ActualHash != "" {
				raw, e := s.Queries.DocumentHash(ctx, a.Username, order, id, v, iv.ActualHash)
				if e != nil {
					docReadError(c, e)
					return
				}
				var h struct {
					ID       string `json:"document_id"`
					Version  int64  `json:"document_version"`
					Stored   string `json:"stored_hash"`
					Provided string `json:"provided_hash"`
					Matched  bool   `json:"matched"`
				}
				if json.Unmarshal(raw, &h) != nil || h.ID != id || h.Version != v || h.Stored != iv.ExpectedHash || h.Provided != iv.ActualHash || h.Matched != (iv.Status == "MATCH") {
					readError(c, chain.ErrProtocol)
					return
				}
			}
			c.JSON(200, iv)
		})
	}
	for _, spec := range []struct{ verb, path, method string }{{"POST", "", "CreateDocument"}, {"PUT", "/:did/draft", "UpdateDocumentDraft"}, {"POST", "/:did/submit", "SubmitDocument"}, {"POST", "/:did/versions", "CreateDocumentVersion"}, {"POST", "/:did/approve", "ApproveDocument"}, {"POST", "/:did/reject", "RejectDocument"}} {
		spec := spec
		g.Handle(spec.verb, spec.path, func(c *gin.Context) {
			a, _ := Principal(c)
			if !chain.AllowedDocumentMethod(a.Username, spec.method) {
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
			order, id := c.Param("id"), c.Param("did")
			req, payload, e := orderinput.BuildDocument(spec.method, order, id, raw, func(upload string) (orderinput.PDF, error) {
				u, e := s.Orders.Files.ResolveUpload(ctx, a.ID, upload, "CONTRACT")
				return orderinput.PDF{Hash: u.Hash, Name: u.Name, URI: u.URI}, e
			}, func(v int64) (orderinput.PDF, error) {
				rec, e := s.Orders.version(ctx, a, order, v)
				if e != nil {
					return orderinput.PDF{}, e
				}
				p := rec.Data.pdfMetadata
				e = s.inspect(ctx, a, files.BusinessKey{Type: "ORDER_VERSION", ID: order, Version: v}, chain.DocumentFile{Hash: p.Hash, Name: p.Name, URI: p.URI})
				return orderinput.PDF{Hash: p.Hash, Name: p.Name, URI: p.URI}, e
			})
			if e != nil {
				writeOperationError(c, e)
				return
			}
			o, e := s.Operations.Prepare(ctx, a, chain.Command{Method: spec.method, BusinessID: order, RequestID: req, Payload: payload})
			if e != nil {
				writeOperationError(c, e)
				return
			}
			if o.Status == "PREPARED" {
				if spec.method != "CreateDocument" {
					_, d, e := s.detail(ctx, a, order, id)
					if e != nil {
						docReadError(c, e)
						return
					}
					var p struct {
						Revision int64 `json:"expected_revision"`
					}
					if json.Unmarshal(payload, &p) != nil {
						invalidRead(c)
						return
					}
					if d.Document.Revision == p.Revision && d.Pending != nil && (spec.method == "SubmitDocument" || spec.method == "ApproveDocument") {
						e = s.inspect(ctx, a, files.BusinessKey{Type: "TRADE_DOCUMENT", ID: id, Version: d.Pending.Version}, d.Pending.DocumentFile)
						if e != nil {
							docReadError(c, e)
							return
						}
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
