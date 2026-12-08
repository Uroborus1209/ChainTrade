package httpapi

import (
	"context"
	"cross_border_trade_app/internal/accounts"
	"cross_border_trade_app/internal/chain"
	"cross_border_trade_app/internal/files"
	"cross_border_trade_app/internal/operations"
	"cross_border_trade_app/internal/orderinput"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/gin-gonic/gin"
)

type operationResult struct {
	operations.Operation
	ReferenceStatus string `json:"reference_status"`
}

func writeOperationError(c *gin.Context, e error) {
	switch {
	case errors.Is(e, chain.ErrWritesDisabled):
		c.JSON(503, gin.H{"error": "WRITES_DISABLED"})
	case errors.Is(e, operations.ErrConflict):
		c.JSON(409, gin.H{"error": "REQUEST_ID_CONFLICT"})
	case errors.Is(e, orderinput.ErrInvalid), errors.Is(e, operations.ErrInvalid):
		invalidRead(c)
	default:
		orderFileError(c, e)
	}
}
func registerOrderWrites(g *gin.RouterGroup, s OrderService) {
	for _, spec := range []struct{ verb, path, method, related string }{
		{"POST", "", "CreateTradeOrder", ""}, {"PUT", "/:id/draft", "UpdateDraftOrder", ""}, {"POST", "/:id/submit", "SubmitTradeOrder", ""}, {"POST", "/:id/send-confirmation", "SendOrderForConfirmation", ""}, {"POST", "/:id/confirm", "ConfirmTradeOrder", ""}, {"POST", "/:id/reject", "RejectTradeOrder", ""}, {"POST", "/:id/amendments", "ProposeOrderAmendment", ""}, {"POST", "/:id/amendments/:aid/approve", "ApproveOrderAmendment", "aid"}, {"POST", "/:id/amendments/:aid/reject", "RejectOrderAmendment", "aid"}, {"POST", "/:id/cancel-draft", "CancelDraftOrder", ""}, {"POST", "/:id/cancellations", "ProposeOrderCancellation", ""}, {"POST", "/:id/cancellations/:cid/approve", "ApproveOrderCancellation", "cid"}, {"POST", "/:id/cancellations/:cid/reject", "RejectOrderCancellation", "cid"},
	} {
		spec := spec
		g.Handle(spec.verb, spec.path, func(c *gin.Context) {
			a, _ := Principal(c)
			if !chain.AllowedOrderMethod(a.Username, spec.method) {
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
			related := ""
			if spec.related != "" {
				related = c.Param(spec.related)
			}
			id, req, payload, e := orderinput.Build(spec.method, c.Param("id"), related, raw, func(upload string) (orderinput.PDF, error) {
				u, e := s.Files.ResolveUpload(ctx, a.ID, upload, "CONTRACT")
				return orderinput.PDF{Hash: u.Hash, Name: u.Name, URI: u.URI}, e
			})
			if e != nil {
				writeOperationError(c, e)
				return
			}
			o, e := s.Operations.Prepare(ctx, a, chain.Command{Method: spec.method, BusinessID: id, RequestID: req, Payload: payload})
			if e != nil {
				writeOperationError(c, e)
				return
			}
			if o.Status == "PREPARED" {
				if e = s.checkBeforeSubmit(ctx, a, o); e != nil {
					writeOperationError(c, e)
					return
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

// 提交前校验订单版本及单证文件
func (s OrderService) checkBeforeSubmit(ctx context.Context, a accounts.Account, o operations.Operation) error {
	if o.Method != "SubmitTradeOrder" && o.Method != "ApproveOrderAmendment" {
		return nil
	}
	var p struct {
		Revision  int64  `json:"expected_revision"`
		Version   int64  `json:"expected_version"`
		Amendment string `json:"amendment_id"`
	}
	if json.Unmarshal(o.Payload, &p) != nil {
		return operations.ErrInvalid
	}
	raw, e := s.Queries.Order(ctx, a.Username, o.BusinessID)
	if e != nil {
		return e
	}
	var current struct {
		ID       string `json:"order_id"`
		Revision int64  `json:"revision"`
		Version  int64  `json:"version"`
		Exporter string `json:"exporter_id"`
		Status   string `json:"status"`
		pdfMetadata
	}
	if json.Unmarshal(raw, &current) != nil || current.ID != o.BusinessID || current.Exporter != a.IdentityID {
		return chain.ErrProtocol
	}
	if current.Revision != p.Revision {
		return nil
	}
	var meta pdfMetadata
	var k files.BusinessKey
	if o.Method == "SubmitTradeOrder" {
		if current.Status != "DRAFT" {
			return nil
		}
		meta = current.pdfMetadata
		k = files.BusinessKey{Type: "ORDER_DRAFT", ID: o.BusinessID, Version: current.Revision}
	} else {
		if current.Version != p.Version || current.Status != "CONFIRMED" {
			return nil
		}
		r, e := s.amendment(ctx, a, o.BusinessID, p.Amendment)
		if e != nil {
			return e
		}
		if r.Status != "PENDING" || r.OldVersion != p.Version {
			return nil
		}
		meta = r.Data
		k = files.BusinessKey{Type: "ORDER_AMENDMENT", ID: r.ID, Version: r.OldVersion}
	}
	result, e := s.Files.InspectBusiness(ctx, a.ID, k, func(_ context.Context, owner int64, key files.BusinessKey) (files.BusinessFile, error) {
		if owner != a.ID || key != k {
			return files.BusinessFile{}, files.ErrInvalid
		}
		return meta.file(k), nil
	})
	if e != nil {
		return e
	}
	if result.Status == "MISSING" {
		return files.ErrMissing
	}
	if result.Status != "MATCH" {
		return files.ErrIntegrity
	}
	return nil
}
