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

type DeliveryQueries interface {
	DeliveryRead(context.Context, string, string, chain.DeliveryQuery) (json.RawMessage, error)
}
type DeliveryService struct {
	Presentation PresentationService
	Queries      DeliveryQueries
	Files        *files.Store
	Operations   operations.Store
}

func deliveryError(c *gin.Context, e error) {
	var b *chain.BusinessError
	if errors.As(e, &b) && b.Code == "ERR_DELIVERY_NOT_FOUND" {
		c.JSON(404, gin.H{"error": b.Code})
		return
	}
	presentationError(c, e)
}
func deliveryFile(d chain.DeliveryReceipt) files.BusinessFile {
	return files.BusinessFile{Key: files.BusinessKey{Type: "DELIVERY_RECEIPT", ID: d.DeliveryID, Version: 1}, Category: "DELIVERY_RECEIPT", Name: d.Name, Hash: d.Hash, URI: d.URI}
}
func (s DeliveryService) ReferenceStatus(ctx context.Context, a accounts.Account, o operations.Operation) string {
	if !chain.IsDeliveryMethod(o.Method) {
		return s.Presentation.ReferenceStatus(ctx, a, o)
	}
	if o.Outcome != "SUCCESS" {
		return "NOT_CONFIRMED"
	}
	if s.record(ctx, a, o) != nil {
		return "PENDING_RECONCILIATION"
	}
	return "RECORDED"
}
func (s DeliveryService) record(ctx context.Context, a accounts.Account, o operations.Operation) error {
	if a.Username != "carrier" || a.ID != o.AccountID || a.IdentityID != o.IdentityID || o.Outcome != "SUCCESS" || s.Operations.Gateway == nil {
		return files.ErrInvalid
	}
	var r chain.DeliveryResult
	if json.Unmarshal(o.Result, &r) != nil || r.OrderID != o.BusinessID || r.RequestID != o.RequestID || r.TxID != o.TxID {
		return chain.ErrProtocol
	}
	ev, e := s.Operations.Gateway.Verify(ctx, a.Username, o.TxID, chain.Command{Method: o.Method, BusinessID: o.BusinessID, RequestID: o.RequestID, Payload: o.Payload})
	if e != nil || ev.Outcome != "SUCCESS" || ev.TxID != o.TxID || !config.EqualJSON(ev.Result, o.Result) {
		return chain.ErrUnconfirmed
	}
	q := chain.DeliveryQuery{OrderID: r.OrderID, DeliveryID: r.DeliveryID}
	raw, e := s.Queries.DeliveryRead(ctx, a.Username, "GetDeliveryReceipt", q)
	if e != nil {
		return e
	}
	d, e := chain.ParseDelivery(raw, q)
	if e != nil || d.DataHash != r.EntityDataHash || d.TxID != o.TxID || d.CarrierID != a.IdentityID {
		return chain.ErrUnconfirmed
	}
	b := deliveryFile(d)
	return s.Files.RecordVerifiedBusinessReference(ctx, a.ID, b.Key, o.TxID, func(_ context.Context, owner int64, k files.BusinessKey, tx string) (files.ConfirmedFile, error) {
		if owner != a.ID || k != b.Key || tx != o.TxID {
			return files.ConfirmedFile{}, files.ErrInvalid
		}
		return files.ConfirmedFile{File: b, TxID: tx, ConfirmedAt: d.CreatedAt}, nil
	})
}
func deliveryQ(c *gin.Context, hash bool) (chain.DeliveryQuery, bool) {
	q := chain.DeliveryQuery{OrderID: c.Param("id"), DeliveryID: c.Param("did")}
	if !readID.MatchString(q.OrderID) || q.DeliveryID != "" && !readID.MatchString(q.DeliveryID) {
		return q, false
	}
	if !hash {
		return q, c.Request.URL.RawQuery == ""
	}
	if len(c.Request.URL.RawQuery) > 256 {
		return q, false
	}
	p, e := url.ParseQuery(c.Request.URL.RawQuery)
	if e != nil || len(p) != 1 {
		return q, false
	}
	for k, v := range p {
		if len(v) != 1 {
			return q, false
		}
		switch k {
		case "file_hash":
			q.FileHash = v[0]
		case "data_hash":
			q.DataHash = v[0]
		default:
			return q, false
		}
	}
	return q, validDeliveryHash(q.FileHash) || validDeliveryHash(q.DataHash)
}
func validDeliveryHash(v string) bool {
	if len(v) != 64 {
		return false
	}
	for _, r := range v {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}
func RegisterDelivery(r *gin.Engine, auth *accounts.Auth, s DeliveryService, origin string) {
	g := r.Group("/api/v1/orders/:id", OriginGuard(origin), RequireAuth(auth))
	for _, spec := range []struct{ path, method string }{{"/deliveries", "GetDeliveryByOrder"}, {"/deliveries/:did", "GetDeliveryReceipt"}, {"/deliveries/:did/verify-hash", "VerifyDeliveryHash"}, {"/delivery-eligibility", "GetDeliveryEligibility"}, {"/lifecycle", "GetTradeLifecycleStatus"}, {"/completion-eligibility", "GetOrderCompletionEligibility"}} {
		spec := spec
		g.GET(spec.path, func(c *gin.Context) {
			a, _ := Principal(c)
			if !chain.DeliveryReader(a.Username, spec.method) {
				denyRead(c)
				return
			}
			q, ok := deliveryQ(c, spec.method == "VerifyDeliveryHash")
			if !ok {
				invalidRead(c)
				return
			}
			raw, e := s.Queries.DeliveryRead(c.Request.Context(), a.Username, spec.method, q)
			if e != nil {
				deliveryError(c, e)
				return
			}
			if !json.Valid(raw) {
				readError(c, chain.ErrProtocol)
				return
			}
			c.Data(200, "application/json; charset=utf-8", raw)
		})
	}
	g.POST("/deliveries", func(c *gin.Context) {
		a, _ := Principal(c)
		if a.Username != "carrier" {
			denyRead(c)
			return
		}
		if s.Operations.Gateway == nil || !s.Operations.Gateway.Enabled() {
			writeOperationError(c, chain.ErrWritesDisabled)
			return
		}
		q, ok := deliveryQ(c, false)
		if !ok {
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
		req, p, e := orderinput.BuildDelivery(q.OrderID, raw, func(id string) (orderinput.PDF, error) {
			u, e := s.Files.ResolveUpload(ctx, a.ID, id, "DELIVERY_RECEIPT")
			return orderinput.PDF{Hash: u.Hash, Name: u.Name, URI: u.URI}, e
		})
		if e != nil {
			writeOperationError(c, e)
			return
		}
		o, e := s.Operations.Prepare(ctx, a, chain.Command{Method: "DeliverGoods", BusinessID: q.OrderID, RequestID: req, Payload: p})
		if e != nil {
			writeOperationError(c, e)
			return
		}
		if o.Status == "PREPARED" {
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
	for _, content := range []bool{true, false} {
		content := content
		path := "/deliveries/:did/integrity"
		if content {
			path = "/deliveries/:did/file"
		}
		g.GET(path, func(c *gin.Context) {
			a, _ := Principal(c)
			if !chain.DeliveryReader(a.Username, "GetDeliveryReceipt") {
				denyRead(c)
				return
			}
			q, ok := deliveryQ(c, false)
			if !ok {
				invalidRead(c)
				return
			}
			ctx := c.Request.Context()
			raw, e := s.Queries.DeliveryRead(ctx, a.Username, "GetDeliveryReceipt", q)
			if e != nil {
				deliveryError(c, e)
				return
			}
			d, e := chain.ParseDelivery(raw, q)
			if e != nil {
				deliveryError(c, e)
				return
			}
			b := deliveryFile(d)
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
					deliveryError(c, e)
				}
				return
			}
			v, e := s.Files.InspectBusiness(ctx, a.ID, b.Key, lookup)
			if e != nil {
				deliveryError(c, e)
				return
			}
			c.JSON(200, v)
		})
	}
}
