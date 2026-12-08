package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strconv"

	"cross_border_trade_app/internal/accounts"
	"cross_border_trade_app/internal/chain"
	"github.com/gin-gonic/gin"
)

type ReadQueries interface {
	Identity(context.Context, string, string) (json.RawMessage, error)
	Order(context.Context, string, string) (json.RawMessage, error)
	List(context.Context, string, string, int) (chain.Page, error)
}

var readID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
var decimalPage = regexp.MustCompile(`^[0-9]{1,3}$`)

func readError(c *gin.Context, err error) {
	var b *chain.BusinessError
	if errors.As(err, &b) {
		switch b.Code {
		case "ERR_PERMISSION_DENIED":
			c.JSON(403, gin.H{"error": b.Code})
			return
		case "ERR_ORDER_NOT_FOUND", "ERR_IDENTITY_NOT_FOUND", "ERR_VERSION_NOT_FOUND", "ERR_AMENDMENT_NOT_FOUND", "ERR_CANCELLATION_NOT_FOUND", "ERR_DOCUMENT_NOT_FOUND":
			c.JSON(404, gin.H{"error": b.Code})
			return
		case "ERR_INVALID_ARGUMENT":
			c.JSON(400, gin.H{"error": b.Code})
			return
		}
		c.JSON(502, gin.H{"error": "CHAIN_REJECTED"})
		return
	}
	switch {
	case errors.Is(err, chain.ErrBinding), errors.Is(err, chain.ErrDisabled):
		c.JSON(403, gin.H{"error": "ERR_PERMISSION_DENIED"})
	case errors.Is(err, chain.ErrProtocol), errors.Is(err, chain.ErrRejected):
		c.JSON(502, gin.H{"error": "CHAIN_RESPONSE_INVALID"})
	default:
		c.JSON(503, gin.H{"error": "CHAIN_UNAVAILABLE"})
	}
}
func invalidRead(c *gin.Context) { c.JSON(400, gin.H{"error": "INVALID_ARGUMENT"}) }
func denyRead(c *gin.Context)    { c.JSON(403, gin.H{"error": "ERR_PERMISSION_DENIED"}) }
func tradeReader(a accounts.Account) bool {
	switch a.Role {
	case "EXPORTER", "IMPORTER", "CARRIER", "BANK":
		return true
	}
	return false
}
func readObject(c *gin.Context, raw json.RawMessage, field, expected string) {
	var obj map[string]json.RawMessage
	var id string
	if json.Unmarshal(raw, &obj) != nil || json.Unmarshal(obj[field], &id) != nil || id != expected {
		readError(c, chain.ErrProtocol)
		return
	}
	c.Data(200, "application/json; charset=utf-8", raw)
}

// 注册受保护的只读接口
func RegisterProtectedReads(r *gin.Engine, auth *accounts.Auth, q ReadQueries, origin string) {
	g := r.Group("/api/v1", OriginGuard(origin), RequireAuth(auth))
	g.GET("/identities/:id", func(c *gin.Context) {
		a, ok := Principal(c)
		if !ok {
			c.Status(500)
			return
		}
		id := c.Param("id")
		if !readID.MatchString(id) || c.Request.URL.RawQuery != "" {
			invalidRead(c)
			return
		}
		if a.Role != "ADMIN" && a.IdentityID != id {
			denyRead(c)
			return
		}
		raw, err := q.Identity(c.Request.Context(), a.Username, id)
		if err != nil {
			readError(c, err)
			return
		}
		readObject(c, raw, "identity_id", id)
	})
	g.GET("/orders", func(c *gin.Context) {
		a, ok := Principal(c)
		if !ok {
			c.Status(500)
			return
		}
		if !tradeReader(a) {
			denyRead(c)
			return
		}
		if len(c.Request.URL.RawQuery) > 16384 {
			invalidRead(c)
			return
		}
		v, err := url.ParseQuery(c.Request.URL.RawQuery)
		if err != nil {
			invalidRead(c)
			return
		}
		for k, vs := range v {
			if (k != "page_size" && k != "cursor" && k != "status") || len(vs) != 1 {
				invalidRead(c)
				return
			}
		}
		size := 20
		if v.Has("page_size") {
			s := v.Get("page_size")
			if !decimalPage.MatchString(s) {
				invalidRead(c)
				return
			}
			size, err = strconv.Atoi(s)
			if err != nil || size < 1 || size > 100 {
				invalidRead(c)
				return
			}
		}
		cursor := v.Get("cursor")
		if len(cursor) > 8192 {
			invalidRead(c)
			return
		}
		var p chain.Page
		status := v.Get("status")
		if !chain.ValidOrderStatus(status) {
			invalidRead(c)
			return
		}
		if status == "" {
			p, err = q.List(c.Request.Context(), a.Username, cursor, size)
		} else if x, ok := q.(interface {
			ListStatus(context.Context, string, string, int, string) (chain.Page, error)
		}); ok {
			p, err = x.ListStatus(c.Request.Context(), a.Username, cursor, size, status)
		} else {
			invalidRead(c)
			return
		}
		if err != nil {
			readError(c, err)
			return
		}
		if p.Items == nil {
			p.Items = []json.RawMessage{}
		}
		c.JSON(200, p)
	})
	g.GET("/orders/:id", func(c *gin.Context) {
		a, ok := Principal(c)
		if !ok {
			c.Status(500)
			return
		}
		if !tradeReader(a) {
			denyRead(c)
			return
		}
		id := c.Param("id")
		if !readID.MatchString(id) || c.Request.URL.RawQuery != "" {
			invalidRead(c)
			return
		}
		raw, err := q.Order(c.Request.Context(), a.Username, id)
		if err != nil {
			readError(c, err)
			return
		}
		readObject(c, raw, "order_id", id)
	})
}
