package httpapi

import (
	"context"
	"cross_border_trade_app/internal/accounts"
	"cross_border_trade_app/internal/chain"
	"cross_border_trade_app/internal/files"
	"cross_border_trade_app/internal/operations"
	"encoding/json"
	"errors"
	"mime"
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

type OrderQueries interface {
	Order(context.Context, string, string) (json.RawMessage, error)
	OrderByContract(context.Context, string, string) (json.RawMessage, error)
	OrderVersion(context.Context, string, string, int64) (json.RawMessage, error)
	OrderVersions(context.Context, string, string, int64, int) (json.RawMessage, error)
	OrderHistory(context.Context, string, string, int64, int) (json.RawMessage, error)
	Amendment(context.Context, string, string) (json.RawMessage, error)
	PendingAmendment(context.Context, string, string) (json.RawMessage, error)
	Cancellation(context.Context, string, string) (json.RawMessage, error)
	PendingCancellation(context.Context, string, string) (json.RawMessage, error)
}

type OrderService struct {
	Queries    OrderQueries
	Files      *files.Store
	Operations operations.Store
}
type pdfMetadata struct {
	Hash string `json:"pdf_hash"`
	Name string `json:"pdf_name"`
	URI  string `json:"pdf_uri"`
}

func (p pdfMetadata) file(k files.BusinessKey) files.BusinessFile {
	return files.BusinessFile{Key: k, Category: "CONTRACT", Name: p.Name, Hash: p.Hash, URI: p.URI}
}

type versionRecord struct {
	OrderID string `json:"order_id"`
	Version int64  `json:"version"`
	Data    struct {
		OrderID string `json:"order_id"`
		pdfMetadata
	} `json:"order_data"`
	TxID      string `json:"tx_id"`
	At        int64  `json:"created_at"`
	Operator  string `json:"operator_id"`
	Operation string `json:"operation"`
}
type amendmentRecord struct {
	OrderID    string      `json:"order_id"`
	ID         string      `json:"amendment_id"`
	OldVersion int64       `json:"old_version"`
	NewVersion int64       `json:"new_version"`
	Data       pdfMetadata `json:"new_order_data"`
	TxID       string      `json:"created_tx_id"`
	At         int64       `json:"created_at"`
	Applicant  string      `json:"applicant_id"`
	Status     string      `json:"status"`
}

func (s OrderService) version(ctx context.Context, a accounts.Account, id string, v int64) (versionRecord, error) {
	var r versionRecord
	raw, e := s.Queries.OrderVersion(ctx, a.Username, id, v)
	if e != nil {
		return r, e
	}
	if json.Unmarshal(raw, &r) != nil || r.OrderID != id || r.Data.OrderID != id || r.Version != v {
		return r, chain.ErrProtocol
	}
	return r, nil
}
func (s OrderService) amendment(ctx context.Context, a accounts.Account, id, aid string) (amendmentRecord, error) {
	var r amendmentRecord
	raw, e := s.Queries.Amendment(ctx, a.Username, aid)
	if e != nil {
		return r, e
	}
	if json.Unmarshal(raw, &r) != nil || r.ID != aid || r.OrderID != id {
		return r, &chain.BusinessError{Code: "ERR_AMENDMENT_NOT_FOUND"}
	}
	return r, nil
}
func (s OrderService) versionLookup(a accounts.Account) files.BusinessLookup {
	return func(ctx context.Context, owner int64, k files.BusinessKey) (files.BusinessFile, error) {
		if owner != a.ID || k.Type != "ORDER_VERSION" || !tradeReader(a) {
			return files.BusinessFile{}, files.ErrInvalid
		}
		v, e := s.version(ctx, a, k.ID, k.Version)
		if e != nil {
			return files.BusinessFile{}, e
		}
		return v.Data.pdfMetadata.file(k), nil
	}
}
func pathNumber(s string, min int64) (int64, bool) {
	if s == "" || len(s) > 19 {
		return 0, false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	v, e := strconv.ParseInt(s, 10, 64)
	return v, e == nil && v >= min
}
func pageQuery(raw, startKey string) (int64, int, bool) {
	if len(raw) > 256 {
		return 0, 0, false
	}
	q, e := url.ParseQuery(raw)
	if e != nil {
		return 0, 0, false
	}
	for k, v := range q {
		if (k != startKey && k != "limit") || len(v) != 1 {
			return 0, 0, false
		}
	}
	start := int64(0)
	n := int64(20)
	ok := true
	if q.Has(startKey) {
		start, ok = pathNumber(q.Get(startKey), 0)
		if !ok {
			return 0, 0, false
		}
	}
	if q.Has("limit") {
		n, ok = pathNumber(q.Get("limit"), 1)
		if !ok || n > 100 {
			return 0, 0, false
		}
	}
	return start, int(n), true
}
func orderReadGuard(c *gin.Context) {
	a, ok := Principal(c)
	if !ok || !tradeReader(a) {
		c.Abort()
		denyRead(c)
		return
	}
	for _, k := range []string{"id", "no", "aid", "cid"} {
		if v := c.Param(k); v != "" && !readID.MatchString(v) {
			c.Abort()
			invalidRead(c)
			return
		}
	}
	c.Next()
}
func businessReadError(c *gin.Context, e error) {
	var b *chain.BusinessError
	if errors.As(e, &b) && b.Code == "ERR_PERMISSION_DENIED" {
		c.JSON(404, gin.H{"error": "ERR_ORDER_NOT_FOUND"})
		return
	}
	readError(c, e)
}
func orderFileError(c *gin.Context, e error) {
	var b *chain.BusinessError
	switch {
	case errors.As(e, &b) || errors.Is(e, chain.ErrTransport) || errors.Is(e, chain.ErrProtocol) || errors.Is(e, chain.ErrBinding) || errors.Is(e, chain.ErrDisabled) || errors.Is(e, chain.ErrRejected) || errors.Is(e, chain.ErrClosed):
		businessReadError(c, e)
	case errors.Is(e, files.ErrMissing):
		c.JSON(404, gin.H{"error": "FILE_MISSING"})
	default:
		fileError(c, e)
	}
}
func RegisterOrderBusiness(r *gin.Engine, auth *accounts.Auth, s OrderService, origin string) {
	g := r.Group("/api/v1/orders", OriginGuard(origin), RequireAuth(auth), orderReadGuard)
	g.GET("/by-contract-no/:no", func(c *gin.Context) {
		if c.Request.URL.RawQuery != "" {
			invalidRead(c)
			return
		}
		a, _ := Principal(c)
		raw, e := s.Queries.OrderByContract(c.Request.Context(), a.Username, c.Param("no"))
		if e != nil {
			businessReadError(c, e)
			return
		}
		readObject(c, raw, "contract_no", c.Param("no"))
	})
	g.GET("/:id/versions", func(c *gin.Context) {
		start, n, ok := pageQuery(c.Request.URL.RawQuery, "start_version")
		if !ok {
			invalidRead(c)
			return
		}
		a, _ := Principal(c)
		raw, e := s.Queries.OrderVersions(c.Request.Context(), a.Username, c.Param("id"), start, n)
		if e != nil {
			businessReadError(c, e)
			return
		}
		readObject(c, raw, "order_id", c.Param("id"))
	})
	g.GET("/:id/history", func(c *gin.Context) {
		start, n, ok := pageQuery(c.Request.URL.RawQuery, "start_sequence")
		if !ok {
			invalidRead(c)
			return
		}
		a, _ := Principal(c)
		raw, e := s.Queries.OrderHistory(c.Request.Context(), a.Username, c.Param("id"), start, n)
		if e != nil {
			businessReadError(c, e)
			return
		}
		readObject(c, raw, "order_id", c.Param("id"))
	})
	g.GET("/:id/versions/:version", func(c *gin.Context) {
		v, ok := pathNumber(c.Param("version"), 1)
		if !ok || c.Request.URL.RawQuery != "" {
			invalidRead(c)
			return
		}
		a, _ := Principal(c)
		raw, e := s.Queries.OrderVersion(c.Request.Context(), a.Username, c.Param("id"), v)
		if e != nil {
			businessReadError(c, e)
			return
		}
		var rec versionRecord
		if json.Unmarshal(raw, &rec) != nil || rec.OrderID != c.Param("id") || rec.Data.OrderID != rec.OrderID || rec.Version != v {
			readError(c, chain.ErrProtocol)
			return
		}
		c.Data(200, "application/json; charset=utf-8", raw)
	})
	for _, spec := range []struct {
		path         string
		pending      bool
		param, field string
		query        func(context.Context, string, string) (json.RawMessage, error)
	}{
		{"/:id/amendments/pending", true, "id", "", s.Queries.PendingAmendment}, {"/:id/amendments/:aid", false, "aid", "amendment_id", s.Queries.Amendment}, {"/:id/cancellations/pending", true, "id", "", s.Queries.PendingCancellation}, {"/:id/cancellations/:cid", false, "cid", "cancellation_id", s.Queries.Cancellation},
	} {
		spec := spec
		g.GET(spec.path, func(c *gin.Context) {
			if c.Request.URL.RawQuery != "" {
				invalidRead(c)
				return
			}
			a, _ := Principal(c)
			raw, e := spec.query(c.Request.Context(), a.Username, c.Param(spec.param))
			if e != nil {
				businessReadError(c, e)
				return
			}
			if spec.pending && strings.TrimSpace(string(raw)) == "null" {
				c.Data(200, "application/json; charset=utf-8", raw)
				return
			}
			var obj map[string]json.RawMessage
			var id, aid string
			if json.Unmarshal(raw, &obj) != nil || json.Unmarshal(obj["order_id"], &id) != nil {
				readError(c, chain.ErrProtocol)
				return
			}
			if id != c.Param("id") {
				c.JSON(404, gin.H{"error": "APPLICATION_NOT_FOUND"})
				return
			}
			if !spec.pending && (json.Unmarshal(obj[spec.field], &aid) != nil || aid != c.Param(spec.param)) {
				readError(c, chain.ErrProtocol)
				return
			}
			c.Data(200, "application/json; charset=utf-8", raw)
		})
	}
	for _, kind := range []string{"file", "integrity"} {
		kind := kind
		g.GET("/:id/versions/:version/"+kind, func(c *gin.Context) {
			v, ok := pathNumber(c.Param("version"), 1)
			if !ok || c.Request.URL.RawQuery != "" {
				invalidRead(c)
				return
			}
			a, _ := Principal(c)
			k := files.BusinessKey{Type: "ORDER_VERSION", ID: c.Param("id"), Version: v}
			if kind == "integrity" {
				x, e := s.Files.InspectBusiness(c.Request.Context(), a.ID, k, s.versionLookup(a))
				if e != nil {
					orderFileError(c, e)
					return
				}
				c.JSON(200, x)
				return
			}
			e := s.Files.WithBusinessContent(c.Request.Context(), a.ID, k, s.versionLookup(a), func(m files.BusinessFile, b []byte) error {
				d := mime.FormatMediaType("attachment", map[string]string{"filename": m.Name})
				if d == "" {
					return files.ErrIntegrity
				}
				c.Header("Content-Disposition", d)
				c.Header("Content-Length", strconv.Itoa(len(b)))
				c.Header("Content-Security-Policy", "sandbox; default-src 'none'")
				c.Header("Accept-Ranges", "none")
				c.Data(200, "application/pdf", b)
				return nil
			})
			if e != nil {
				orderFileError(c, e)
			}
		})
	}
	registerOrderWrites(g, s)
}
