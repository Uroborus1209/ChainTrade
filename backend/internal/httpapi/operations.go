package httpapi

import (
	"context"
	"cross_border_trade_app/internal/accounts"
	"cross_border_trade_app/internal/operations"
	"errors"
	"github.com/gin-gonic/gin"
	"net/url"
	"strconv"
)

func operationError(c *gin.Context, e error) {
	switch {
	case errors.Is(e, operations.ErrInvalid):
		c.JSON(400, gin.H{"error": "INVALID_ARGUMENT"})
	case errors.Is(e, operations.ErrNotFound):
		c.JSON(404, gin.H{"error": "OPERATION_NOT_FOUND"})
	default:
		c.JSON(503, gin.H{"error": "OPERATION_UNAVAILABLE"})
	}
}
func RegisterOperations(r *gin.Engine, auth *accounts.Auth, s operations.Store, origin string, reference ...func(context.Context, accounts.Account, operations.Operation) string) {
	g := r.Group("/api/v1/operations", OriginGuard(origin), RequireAuth(auth))
	g.GET("", func(c *gin.Context) {
		a, _ := Principal(c)
		if len(c.Request.URL.RawQuery) > 512 {
			invalidRead(c)
			return
		}
		q, e := url.ParseQuery(c.Request.URL.RawQuery)
		if e != nil {
			invalidRead(c)
			return
		}
		for k, v := range q {
			if (k != "page_size" && k != "cursor") || len(v) != 1 {
				invalidRead(c)
				return
			}
		}
		n := 20
		if q.Has("page_size") {
			n, e = strconv.Atoi(q.Get("page_size"))
			if e != nil || !decimalPage.MatchString(q.Get("page_size")) {
				invalidRead(c)
				return
			}
		}
		items, next, e := s.List(c.Request.Context(), a, q.Get("cursor"), n)
		if e != nil {
			operationError(c, e)
			return
		}
		c.JSON(200, gin.H{"items": items, "has_more": next != "", "next_cursor": next})
	})
	g.GET("/:id", func(c *gin.Context) {
		a, _ := Principal(c)
		if c.Request.URL.RawQuery != "" {
			invalidRead(c)
			return
		}
		o, e := s.Get(c.Request.Context(), a, c.Param("id"))
		if e != nil {
			operationError(c, e)
			return
		}
		c.JSON(200, o)
	})
	g.POST("/:id/reconcile", func(c *gin.Context) {
		a, _ := Principal(c)
		if c.Request.URL.RawQuery != "" || c.Request.ContentLength != 0 || len(c.Request.TransferEncoding) > 0 {
			invalidRead(c)
			return
		}
		o, e := s.Reconcile(c.Request.Context(), a, c.Param("id"))
		if e != nil {
			operationError(c, e)
			return
		}
		if len(reference) > 0 {
			c.JSON(200, operationResult{o, reference[0](c.Request.Context(), a, o)})
			return
		}
		c.JSON(200, o)
	})
}
