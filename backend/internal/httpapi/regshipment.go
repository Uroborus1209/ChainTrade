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
	"strings"
)

type RegShipmentQueries interface {
	RegShipmentRead(context.Context, string, string, chain.RegShipmentQuery) (json.RawMessage, error)
}
type RegShipmentService struct {
	Queries           RegShipmentQueries
	Files             *files.Store
	Grants, Shipments operations.Store
	BL                BLService
}

func regShipmentError(c *gin.Context, e error) {
	var b *chain.BusinessError
	if errors.As(e, &b) {
		switch b.Code {
		case "ERR_BL_REGULATORY_ACCESS_REQUIRED", "ERR_TRADE_REGULATORY_ACCESS_REQUIRED":
			c.JSON(403, gin.H{"error": b.Code})
			return
		case "ERR_SHIPMENT_NOT_FOUND":
			c.JSON(404, gin.H{"error": b.Code})
			return
		}
	}
	orderFileError(c, e)
}
func regQ(c *gin.Context) chain.RegShipmentQuery {
	return chain.RegShipmentQuery{OrderID: c.Param("id"), IdentityID: c.Param("identity"), Scope: c.Param("scope"), ShipmentID: c.Param("sid"), EventID: c.Param("eid")}
}
func regParams(q chain.RegShipmentQuery) bool {
	if !readID.MatchString(q.OrderID) {
		return false
	}
	for _, v := range []string{q.IdentityID, q.ShipmentID, q.EventID} {
		if v != "" && !readID.MatchString(v) {
			return false
		}
	}
	return q.Scope == "" || chain.ScopeRole(q.Scope) != ""
}
func (s RegShipmentService) ReferenceStatus(ctx context.Context, a accounts.Account, o operations.Operation) string {
	if chain.IsGrantMethod(o.Method) {
		if o.Outcome == "SUCCESS" {
			return "NOT_REQUIRED"
		}
		return "NOT_CONFIRMED"
	}
	if !chain.IsShipmentMethod(o.Method) {
		return s.BL.ReferenceStatus(ctx, a, o)
	}
	if o.Outcome != "SUCCESS" {
		return "NOT_CONFIRMED"
	}
	var p struct {
		Evidence *chain.DocumentFile `json:"evidence"`
	}
	if json.Unmarshal(o.Payload, &p) != nil {
		return "PENDING_RECONCILIATION"
	}
	if p.Evidence == nil {
		return "NOT_REQUIRED"
	}
	if s.record(ctx, a, o) != nil {
		return "PENDING_RECONCILIATION"
	}
	return "RECORDED"
}
func (s RegShipmentService) event(ctx context.Context, a accounts.Account, q chain.RegShipmentQuery) (chain.ShipmentEvent, error) {
	var h chain.ShipmentEvent
	raw, e := s.Queries.RegShipmentRead(ctx, a.Username, "GetShipmentEvent", q)
	if e != nil {
		return h, e
	}
	if json.Unmarshal(raw, &h) != nil || h.OrderID != q.OrderID || h.ShipmentID != q.ShipmentID || h.EventID != q.EventID || h.Revision < 1 || h.Revision != h.Sequence || chain.ShipmentEventHash(h) != h.DataHash {
		return h, chain.ErrProtocol
	}
	return h, nil
}
func eventFile(k files.BusinessKey, f chain.DocumentFile) files.BusinessFile {
	return files.BusinessFile{Key: k, Category: "SHIPMENT_EVIDENCE", Name: f.Name, Hash: f.Hash, URI: f.URI}
}
func (s RegShipmentService) record(ctx context.Context, a accounts.Account, o operations.Operation) error {
	if o.AccountID != a.ID || o.IdentityID != a.IdentityID {
		return files.ErrInvalid
	}
	var r chain.ShipmentResult
	if json.Unmarshal(o.Result, &r) != nil || r.OrderID != o.BusinessID || r.TxID != o.TxID || r.RequestID != o.RequestID {
		return chain.ErrProtocol
	}
	ev, e := s.Shipments.Gateway.Verify(ctx, a.Username, o.TxID, chain.Command{Method: o.Method, BusinessID: o.BusinessID, RequestID: o.RequestID, Payload: o.Payload})
	if e != nil || ev.Outcome != "SUCCESS" || !config.EqualJSON(ev.Result, o.Result) {
		return chain.ErrUnconfirmed
	}
	h, e := s.event(ctx, a, chain.RegShipmentQuery{OrderID: r.OrderID, ShipmentID: r.ShipmentID, EventID: r.EventID})
	if e != nil || h.Evidence == nil || h.TxID != o.TxID || h.DataHash != r.EventDataHash {
		return chain.ErrUnconfirmed
	}
	k := files.BusinessKey{Type: "SHIPMENT_EVENT", ID: h.EventID, Version: h.Sequence}
	return s.Files.RecordVerifiedBusinessReference(ctx, a.ID, k, o.TxID, func(_ context.Context, owner int64, key files.BusinessKey, tx string) (files.ConfirmedFile, error) {
		if owner != a.ID || key != k || tx != o.TxID {
			return files.ConfirmedFile{}, files.ErrInvalid
		}
		return files.ConfirmedFile{File: eventFile(k, *h.Evidence), TxID: tx, ConfirmedAt: h.Timestamp}, nil
	})
}
func RegisterRegShipment(r *gin.Engine, auth *accounts.Auth, s RegShipmentService, origin string) {
	g := r.Group("/api/v1/orders/:id", OriginGuard(origin), RequireAuth(auth))
	for _, spec := range []struct{ path, method, page string }{{"/regulatory/bl/grants/:identity", "GetBLRegulatoryAccess", ""}, {"/regulatory/bl/summary", "GetBLRegulatorySummary", ""}, {"/regulatory/trade/grants", "ListTradeRegulatoryAccess", "cursor"}, {"/regulatory/trade/grants/:identity/:scope", "GetTradeRegulatoryAccess", ""}, {"/regulatory/trade/grants/:identity/:scope/history", "GetTradeRegulatoryHistory", "start_revision"}, {"/shipments", "GetShipmentByOrder", ""}, {"/shipments/:sid", "GetShipment", ""}, {"/shipments/:sid/events", "ListShipmentEvents", "start_sequence"}, {"/shipments/:sid/events/:eid", "GetShipmentEvent", ""}, {"/shipments/:sid/events/:eid/verify-file-hash", "VerifyShipmentEvidenceHash", "file_hash"}} {
		spec := spec
		g.GET(spec.path, func(c *gin.Context) {
			a, _ := Principal(c)
			if !chain.RegShipmentReader(a.Username, spec.method) {
				denyRead(c)
				return
			}
			q := regQ(c)
			if !regParams(q) {
				invalidRead(c)
				return
			}
			if q.IdentityID != "" && a.Role != "ADMIN" && a.IdentityID != q.IdentityID {
				denyRead(c)
				return
			}
			raw := c.Request.URL.RawQuery
			switch spec.page {
			case "":
				if raw != "" {
					invalidRead(c)
					return
				}
			case "start_revision", "start_sequence":
				start, n, ok := pageQuery(raw, spec.page)
				if !ok {
					invalidRead(c)
					return
				}
				q.Limit = int64(n)
				if spec.page == "start_revision" {
					q.StartRevision = start
				} else {
					q.StartSequence = start
				}
			case "cursor":
				p, e := url.ParseQuery(raw)
				if e != nil || len(raw) > 512 {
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
				if q.Cursor != "" {
					parts := strings.Split(q.Cursor, ":")
					if len(parts) != 2 || !readID.MatchString(parts[0]) || chain.ScopeRole(parts[1]) == "" {
						invalidRead(c)
						return
					}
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
			case "file_hash":
				p, e := url.ParseQuery(raw)
				q.FileHash = p.Get("file_hash")
				if e != nil || len(p) != 1 || len(p["file_hash"]) != 1 || len(q.FileHash) != 64 || strings.Trim(q.FileHash, "0123456789abcdef") != "" {
					invalidRead(c)
					return
				}
			}
			out, e := s.Queries.RegShipmentRead(c.Request.Context(), a.Username, spec.method, q)
			if e != nil {
				regShipmentError(c, e)
				return
			}
			if !json.Valid(out) {
				readError(c, chain.ErrProtocol)
				return
			}
			c.Data(200, "application/json; charset=utf-8", out)
		})
	}
	for _, spec := range []struct{ path, method string }{{"/regulatory/bl/grants", "GrantBLRegulatoryAccess"}, {"/regulatory/bl/grants/:identity/revoke", "RevokeBLRegulatoryAccess"}, {"/regulatory/trade/grants", "GrantTradeRegulatoryAccess"}, {"/regulatory/trade/grants/:identity/:scope/revoke", "RevokeTradeRegulatoryAccess"}, {"/shipments", "CreateShipment"}, {"/shipments/:sid/departure", "RecordDeparture"}, {"/shipments/:sid/transit-events", "RecordTransitEvent"}, {"/shipments/:sid/arrival", "RecordArrival"}, {"/shipments/:sid/remarks", "RecordShipmentRemark"}} {
		spec := spec
		g.POST(spec.path, func(c *gin.Context) {
			a, _ := Principal(c)
			if !chain.AllowedRegShipmentMethod(a.Username, spec.method) {
				denyRead(c)
				return
			}
			store := s.Shipments
			if chain.IsGrantMethod(spec.method) {
				store = s.Grants
			}
			if store.Gateway == nil || !store.Gateway.Enabled() {
				writeOperationError(c, chain.ErrWritesDisabled)
				return
			}
			q := regQ(c)
			if !regParams(q) || c.Request.URL.RawQuery != "" {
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
			var req string
			var payload []byte
			if chain.IsGrantMethod(spec.method) {
				req, payload, e = orderinput.BuildGrant(spec.method, q.OrderID, q.IdentityID, q.Scope, raw)
			} else {
				req, payload, e = orderinput.BuildShipment(spec.method, q.OrderID, q.ShipmentID, raw, func(id string) (orderinput.PDF, error) {
					u, e := s.Files.ResolveUpload(ctx, a.ID, id, "SHIPMENT_EVIDENCE")
					return orderinput.PDF{Hash: u.Hash, Name: u.Name, URI: u.URI}, e
				})
			}
			if e != nil {
				writeOperationError(c, e)
				return
			}
			o, e := store.Prepare(ctx, a, chain.Command{Method: spec.method, BusinessID: q.OrderID, RequestID: req, Payload: payload})
			if e != nil {
				writeOperationError(c, e)
				return
			}
			if o.Status == "PREPARED" {
				o, e = store.Execute(ctx, a, o.ID)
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
	for _, spec := range []struct {
		path    string
		content bool
	}{{"/shipments/:sid/events/:eid/file", true}, {"/shipments/:sid/events/:eid/integrity", false}} {
		spec := spec
		g.GET(spec.path, func(c *gin.Context) {
			a, _ := Principal(c)
			if !chain.BLReader(a.Username) {
				denyRead(c)
				return
			}
			q := regQ(c)
			if !regParams(q) || c.Request.URL.RawQuery != "" {
				invalidRead(c)
				return
			}
			ctx := c.Request.Context()
			h, e := s.event(ctx, a, q)
			if e != nil {
				regShipmentError(c, e)
				return
			}
			if h.Evidence == nil {
				c.JSON(404, gin.H{"error": "FILE_NOT_FOUND"})
				return
			}
			k := files.BusinessKey{Type: "SHIPMENT_EVENT", ID: h.EventID, Version: h.Sequence}
			lookup := func(_ context.Context, owner int64, key files.BusinessKey) (files.BusinessFile, error) {
				if owner != a.ID || key != k {
					return files.BusinessFile{}, files.ErrInvalid
				}
				b := eventFile(k, *h.Evidence)
				if h.EventType == "DELIVERY" {
					b.Category = "DELIVERY_RECEIPT"
				}
				return b, nil
			}
			if spec.content {
				e = s.Files.WithBusinessContent(ctx, a.ID, k, lookup, func(f files.BusinessFile, b []byte) error {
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
					regShipmentError(c, e)
				}
				return
			}
			v, e := s.Files.InspectBusiness(ctx, a.ID, k, lookup)
			if e != nil {
				regShipmentError(c, e)
				return
			}
			c.JSON(200, v)
		})
	}
	r.GET("/api/v1/regulatory/orders", OriginGuard(origin), RequireAuth(auth), func(c *gin.Context) {
		a, _ := Principal(c)
		if a.Role != "CUSTOMS" && a.Role != "INSPECTOR" {
			denyRead(c)
			return
		}
		p, e := url.ParseQuery(c.Request.URL.RawQuery)
		if e != nil || len(c.Request.URL.RawQuery) > 512 {
			invalidRead(c)
			return
		}
		for k, v := range p {
			if (k != "cursor" && k != "limit") || len(v) != 1 {
				invalidRead(c)
				return
			}
		}
		cursor := p.Get("cursor")
		if cursor != "" && !readID.MatchString(cursor) {
			invalidRead(c)
			return
		}
		limit := int64(20)
		if p.Has("limit") {
			n, ok := pathNumber(p.Get("limit"), 1)
			if !ok || n > 100 {
				invalidRead(c)
				return
			}
			limit = n
		}
		ctx := c.Request.Context()
		rows, e := s.Grants.DB.QueryContext(ctx, `SELECT DISTINCT business_id FROM operations WHERE method IN ('GrantBLRegulatoryAccess','GrantTradeRegulatoryAccess') AND outcome='SUCCESS' AND json_extract(CAST(payload AS TEXT),'$.identity_id')=? AND business_id>? ORDER BY business_id LIMIT ?`, a.IdentityID, cursor, limit+1)
		if e != nil {
			operationError(c, e)
			return
		}
		ids := []string{}
		for rows.Next() {
			var id string
			if e = rows.Scan(&id); e != nil {
				rows.Close()
				operationError(c, e)
				return
			}
			ids = append(ids, id)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			operationError(c, e)
			return
		}
		more := int64(len(ids)) > limit
		if more {
			ids = ids[:limit]
		}
		items := []gin.H{}
		for _, id := range ids {
			scopes := []string{}
			bl := false
			for _, scope := range []string{"", "CARGO_INSPECTION", "ORIGIN_CERTIFICATION", "CUSTOMS_REVIEW", "CUSTOMS_RELEASE"} {
				if scope != "" && chain.ScopeRole(scope) != a.Role {
					continue
				}
				method := "GetTradeRegulatoryAccess"
				if scope == "" {
					method = "GetBLRegulatoryAccess"
				}
				raw, e := s.Queries.RegShipmentRead(ctx, a.Username, method, chain.RegShipmentQuery{OrderID: id, IdentityID: a.IdentityID, Scope: scope})
				if e != nil {
					var be *chain.BusinessError
					if errors.As(e, &be) && (be.Code == "ERR_BL_REGULATORY_ACCESS_REQUIRED" || be.Code == "ERR_TRADE_REGULATORY_ACCESS_REQUIRED" || be.Code == "ERR_PERMISSION_DENIED" || be.Code == "ERR_ORDER_NOT_FOUND") {
						continue
					}
					regShipmentError(c, e)
					return
				}
				var grant chain.GrantRecord
				if json.Unmarshal(raw, &grant) != nil || grant.OrderID != id || grant.IdentityID != a.IdentityID || grant.Scope != scope || grant.Role != a.Role || (grant.Status != "ACTIVE" && grant.Status != "REVOKED") {
					readError(c, chain.ErrProtocol)
					return
				}
				if grant.Status == "ACTIVE" {
					if scope == "" {
						bl = true
					} else {
						scopes = append(scopes, scope)
					}
				}
			}
			if bl || len(scopes) > 0 {
				items = append(items, gin.H{"order_id": id, "bl_access": bl, "scopes": scopes})
			}
		}
		next := ""
		if more {
			next = ids[len(ids)-1]
		}
		c.JSON(200, gin.H{"items": items, "has_more": more, "next_cursor": next, "scope": "LOCAL_CONFIRMED_CANDIDATES"})
	})
}
