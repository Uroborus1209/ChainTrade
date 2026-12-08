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

type InspectionOriginQueries interface {
	InspectionOriginRead(context.Context, string, string, chain.InspectionOriginQuery) (json.RawMessage, error)
}
type InspectionOriginService struct {
	Reg                  RegShipmentService
	Queries              InspectionOriginQueries
	Files                *files.Store
	Inspections, Origins operations.Store
}

func ioError(c *gin.Context, e error) {
	var b *chain.BusinessError
	if errors.As(e, &b) {
		switch b.Code {
		case "ERR_INSPECTION_NOT_FOUND", "ERR_ORIGIN_NOT_FOUND", "ERR_ORIGIN_APPLICATION_NOT_FOUND":
			c.JSON(404, gin.H{"error": b.Code})
			return
		}
	}
	regShipmentError(c, e)
}
func ioQ(c *gin.Context) (chain.InspectionOriginQuery, bool) {
	q := chain.InspectionOriginQuery{OrderID: c.Param("id"), InspectionID: c.Param("iid"), ReportID: c.Param("rid"), ApplicationID: c.Param("aid"), OriginID: c.Param("oid")}
	if !readID.MatchString(q.OrderID) {
		return q, false
	}
	for _, v := range []string{q.InspectionID, q.ReportID, q.ApplicationID, q.OriginID} {
		if v != "" && !readID.MatchString(v) {
			return q, false
		}
	}
	if v := c.Param("version"); v != "" {
		n, ok := pathNumber(v, 1)
		if !ok {
			return q, false
		}
		q.Version = n
	}
	return q, true
}
func ioPage(q *chain.InspectionOriginQuery, raw, mode string) bool {
	if mode == "" {
		return raw == ""
	}
	if mode == "start_revision" || mode == "start_version" {
		start, n, ok := pageQuery(raw, mode)
		if !ok {
			return false
		}
		q.Limit = int64(n)
		if mode == "start_revision" {
			q.StartRevision = start
		} else {
			q.StartVersion = start
		}
		return true
	}
	if len(raw) > 512 {
		return false
	}
	p, e := url.ParseQuery(raw)
	if e != nil {
		return false
	}
	for k, v := range p {
		if len(v) != 1 {
			return false
		}
		switch mode {
		case "cursor":
			if k != "cursor" && k != "limit" && k != "contract_version" {
				return false
			}
		case "contract_version":
			if k != "contract_version" {
				return false
			}
		case "hash":
			if k != "file_hash" && k != "data_hash" {
				return false
			}
		case "file_hash":
			if k != "file_hash" {
				return false
			}
		default:
			return false
		}
	}
	if mode == "hash" || mode == "file_hash" {
		if len(p) != 1 {
			return false
		}
		q.FileHash = p.Get("file_hash")
		q.DataHash = p.Get("data_hash")
		h := q.FileHash
		if h == "" {
			h = q.DataHash
		}
		return len(h) == 64 && strings.Trim(h, "0123456789abcdef") == ""
	}
	if p.Has("contract_version") {
		n, ok := pathNumber(p.Get("contract_version"), 1)
		if !ok {
			return false
		}
		q.ContractVersion = n
	}
	if mode == "cursor" {
		q.Cursor = p.Get("cursor")
		if q.Cursor != "" && !readID.MatchString(q.Cursor) {
			return false
		}
		q.Limit = 20
		if p.Has("limit") {
			n, ok := pathNumber(p.Get("limit"), 1)
			if !ok || n > 100 {
				return false
			}
			q.Limit = n
		}
	}
	return true
}
func (s InspectionOriginService) store(m string) operations.Store {
	if chain.IsInspectionMethod(m) {
		return s.Inspections
	}
	return s.Origins
}
func (s InspectionOriginService) file(ctx context.Context, a accounts.Account, q chain.InspectionOriginQuery) (chain.IOFile, files.BusinessFile, error) {
	method, cat, typ, id, v := "GetInspectionReport", "INSPECTION_REPORT", "INSPECTION_REPORT", q.ReportID, int64(1)
	if q.OriginID != "" {
		method, cat, typ, id, v = "GetOriginVersion", "CERTIFICATE_OF_ORIGIN", "ORIGIN_VERSION", q.OriginID, q.Version
	}
	raw, e := s.Queries.InspectionOriginRead(ctx, a.Username, method, q)
	if e != nil {
		return chain.IOFile{}, files.BusinessFile{}, e
	}
	f, e := chain.ParseIOFile(raw, q)
	if e != nil {
		return f, files.BusinessFile{}, e
	}
	return f, files.BusinessFile{Key: files.BusinessKey{Type: typ, ID: id, Version: v}, Category: cat, Name: f.Name, Hash: f.Hash, URI: f.URI}, nil
}
func (s InspectionOriginService) ReferenceStatus(ctx context.Context, a accounts.Account, o operations.Operation) string {
	if !chain.IsInspectionOriginMethod(o.Method) {
		return s.Reg.ReferenceStatus(ctx, a, o)
	}
	if o.Outcome != "SUCCESS" {
		return "NOT_CONFIRMED"
	}
	if o.Method != "ApproveInspection" && o.Method != "RejectInspection" && o.Method != "ApproveOriginApplication" {
		return "NOT_REQUIRED"
	}
	if s.record(ctx, a, o) != nil {
		return "PENDING_RECONCILIATION"
	}
	return "RECORDED"
}
func (s InspectionOriginService) record(ctx context.Context, a accounts.Account, o operations.Operation) error {
	if a.ID != o.AccountID || a.IdentityID != o.IdentityID || a.Role != "INSPECTOR" || o.Outcome != "SUCCESS" || s.store(o.Method).Gateway == nil {
		return files.ErrInvalid
	}
	var r chain.InspectionOriginResult
	var p chain.DocumentFile
	if json.Unmarshal(o.Result, &r) != nil || json.Unmarshal(o.Payload, &p) != nil || r.OrderID != o.BusinessID || r.RequestID != o.RequestID || r.TxID != o.TxID {
		return chain.ErrProtocol
	}
	ev, e := s.store(o.Method).Gateway.Verify(ctx, a.Username, o.TxID, chain.Command{Method: o.Method, BusinessID: o.BusinessID, RequestID: o.RequestID, Payload: o.Payload})
	if e != nil || ev.TxID != o.TxID || ev.Outcome != "SUCCESS" || !config.EqualJSON(ev.Result, o.Result) {
		return chain.ErrUnconfirmed
	}
	q := chain.InspectionOriginQuery{OrderID: r.OrderID, ReportID: r.ReportID, InspectionID: r.ApplicationID}
	expectedHash := r.ReportDataHash
	if o.Method == "ApproveOriginApplication" {
		q = chain.InspectionOriginQuery{OrderID: r.OrderID, OriginID: r.EntityID, Version: r.Version}
		expectedHash = r.EntityDataHash
	}
	f, b, e := s.file(ctx, a, q)
	if e != nil || f.DocumentFile != p || f.DataHash != expectedHash || f.ContractVersion != r.ContractVersion {
		return chain.ErrUnconfirmed
	}
	at := f.CreatedAt
	if q.OriginID != "" {
		at = f.IssuedAt
	}
	if at <= 0 {
		return chain.ErrUnconfirmed
	}
	return s.Files.RecordVerifiedBusinessReference(ctx, a.ID, b.Key, o.TxID, func(_ context.Context, owner int64, k files.BusinessKey, tx string) (files.ConfirmedFile, error) {
		if owner != a.ID || k != b.Key || tx != o.TxID {
			return files.ConfirmedFile{}, files.ErrInvalid
		}
		return files.ConfirmedFile{File: b, TxID: tx, ConfirmedAt: at}, nil
	})
}
func RegisterInspectionOrigin(r *gin.Engine, auth *accounts.Auth, s InspectionOriginService, origin string) {
	g := r.Group("/api/v1/orders/:id", OriginGuard(origin), RequireAuth(auth))
	for _, spec := range []struct{ path, method, mode string }{
		{"/inspections", "ListInspections", "cursor"}, {"/inspections/:iid", "GetInspection", ""}, {"/inspections/:iid/history", "GetInspectionHistory", "start_revision"}, {"/inspections/:iid/reports/:rid", "GetInspectionReport", ""}, {"/inspections/:iid/reports/:rid/verify-file-hash", "VerifyInspectionReportHash", "file_hash"},
		{"/origin-applications", "ListOriginApplications", "cursor"}, {"/origin-applications/:aid", "GetOriginApplication", ""}, {"/origin-applications/:aid/history", "GetOriginHistory", "start_revision"}, {"/origins", "GetOriginByOrder", "contract_version"}, {"/origins/:oid", "GetOriginCertificate", ""}, {"/origins/:oid/versions", "ListOriginVersions", "start_version"}, {"/origins/:oid/versions/:version", "GetOriginVersion", ""}, {"/origins/:oid/history", "GetOriginHistory", "start_revision"}, {"/origins/:oid/versions/:version/verify-hash", "VerifyOriginHash", "hash"},
	} {
		spec := spec
		g.GET(spec.path, func(c *gin.Context) {
			a, _ := Principal(c)
			if !chain.InspectionOriginReader(a.Username, spec.method) {
				denyRead(c)
				return
			}
			q, ok := ioQ(c)
			if !ok || !ioPage(&q, c.Request.URL.RawQuery, spec.mode) {
				invalidRead(c)
				return
			}
			raw, e := s.Queries.InspectionOriginRead(c.Request.Context(), a.Username, spec.method, q)
			if e != nil {
				ioError(c, e)
				return
			}
			if !json.Valid(raw) {
				readError(c, chain.ErrProtocol)
				return
			}
			c.Data(200, "application/json; charset=utf-8", raw)
		})
	}
	for _, spec := range []struct{ verb, path, method string }{
		{"POST", "/inspections", "RequestInspection"}, {"POST", "/inspections/:iid/withdraw", "WithdrawInspection"}, {"POST", "/inspections/:iid/approve", "ApproveInspection"}, {"POST", "/inspections/:iid/reject", "RejectInspection"},
		{"POST", "/origin-applications", "CreateOriginApplication"}, {"PUT", "/origin-applications/:aid/draft", "UpdateOriginApplicationDraft"}, {"POST", "/origin-applications/:aid/submit", "SubmitOriginApplication"}, {"POST", "/origin-applications/:aid/withdraw", "WithdrawOriginApplication"}, {"POST", "/origin-applications/:aid/approve", "ApproveOriginApplication"}, {"POST", "/origin-applications/:aid/reject", "RejectOriginApplication"},
	} {
		spec := spec
		g.Handle(spec.verb, spec.path, func(c *gin.Context) {
			a, _ := Principal(c)
			if !chain.AllowedInspectionOriginMethod(a.Username, spec.method) {
				denyRead(c)
				return
			}
			store := s.store(spec.method)
			if store.Gateway == nil || !store.Gateway.Enabled() {
				writeOperationError(c, chain.ErrWritesDisabled)
				return
			}
			q, ok := ioQ(c)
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
			entity, category := q.ApplicationID, "CERTIFICATE_OF_ORIGIN"
			if chain.IsInspectionMethod(spec.method) {
				entity, category = q.InspectionID, "INSPECTION_REPORT"
			}
			req, payload, e := orderinput.BuildInspectionOrigin(spec.method, q.OrderID, entity, raw, func(id string) (orderinput.PDF, error) {
				u, e := s.Files.ResolveUpload(ctx, a.ID, id, category)
				return orderinput.PDF{Hash: u.Hash, Name: u.Name, URI: u.URI}, e
			})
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
	for _, base := range []string{"/inspections/:iid/reports/:rid", "/origins/:oid/versions/:version"} {
		for _, content := range []bool{true, false} {
			content := content
			path := base + "/integrity"
			if content {
				path = base + "/file"
			}
			g.GET(path, func(c *gin.Context) {
				a, _ := Principal(c)
				if !chain.InspectionOriginReader(a.Username, "GetInspectionReport") {
					denyRead(c)
					return
				}
				q, ok := ioQ(c)
				if !ok || c.Request.URL.RawQuery != "" {
					invalidRead(c)
					return
				}
				ctx := c.Request.Context()
				_, f, e := s.file(ctx, a, q)
				if e != nil {
					ioError(c, e)
					return
				}
				lookup := func(_ context.Context, owner int64, k files.BusinessKey) (files.BusinessFile, error) {
					if owner != a.ID || k != f.Key {
						return files.BusinessFile{}, files.ErrInvalid
					}
					return f, nil
				}
				if content {
					e = s.Files.WithBusinessContent(ctx, a.ID, f.Key, lookup, func(f files.BusinessFile, b []byte) error {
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
						ioError(c, e)
					}
					return
				}
				v, e := s.Files.InspectBusiness(ctx, a.ID, f.Key, lookup)
				if e != nil {
					ioError(c, e)
					return
				}
				c.JSON(200, v)
			})
		}
	}
	for _, inspection := range []bool{true, false} {
		inspection := inspection
		path := "/regulatory/origin-applications"
		if inspection {
			path = "/regulatory/inspections"
		}
		g.GET(path, func(c *gin.Context) {
			a, _ := Principal(c)
			if a.Role != "INSPECTOR" {
				denyRead(c)
				return
			}
			q, ok := ioQ(c)
			if !ok || !ioPage(&q, c.Request.URL.RawQuery, "cursor") || q.ContractVersion != 0 {
				invalidRead(c)
				return
			}
			method, key, read := "CreateOriginApplication", "application_id", "GetOriginApplication"
			store := s.Origins
			if inspection {
				method, key, read = "RequestInspection", "inspection_id", "GetInspection"
				store = s.Inspections
			}
			ctx := c.Request.Context()
			rows, e := store.DB.QueryContext(ctx, `SELECT DISTINCT json_extract(CAST(payload AS TEXT),?) AS entity FROM operations WHERE method=? AND outcome='SUCCESS' AND business_id=? AND json_extract(CAST(payload AS TEXT),'$.inspector_id')=? AND entity>? ORDER BY entity LIMIT ?`, "$."+key, method, q.OrderID, a.IdentityID, q.Cursor, q.Limit+1)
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
			more := int64(len(ids)) > q.Limit
			if more {
				ids = ids[:q.Limit]
			}
			items := []gin.H{}
			for _, id := range ids {
				one := chain.InspectionOriginQuery{OrderID: q.OrderID, ApplicationID: id}
				if inspection {
					one.ApplicationID = ""
					one.InspectionID = id
				}
				raw, e := s.Queries.InspectionOriginRead(ctx, a.Username, read, one)
				if e != nil {
					var b *chain.BusinessError
					if errors.As(e, &b) && (b.Code == "ERR_PERMISSION_DENIED" || b.Code == "ERR_ORDER_NOT_FOUND" || b.Code == "ERR_TRADE_REGULATORY_ACCESS_REQUIRED" || b.Code == "ERR_INSPECTION_NOT_FOUND" || b.Code == "ERR_ORIGIN_APPLICATION_NOT_FOUND") {
						continue
					}
					ioError(c, e)
					return
				}
				if inspection {
					var wrap struct {
						Application json.RawMessage `json:"application"`
					}
					if json.Unmarshal(raw, &wrap) != nil || len(wrap.Application) == 0 {
						readError(c, chain.ErrProtocol)
						return
					}
					raw = wrap.Application
				}
				var v struct {
					OrderID       string `json:"order_id"`
					InspectionID  string `json:"inspection_id"`
					ApplicationID string `json:"application_id"`
					InspectorID   string `json:"inspector_id"`
					Status        string `json:"status"`
					Revision      int64  `json:"revision"`
				}
				if json.Unmarshal(raw, &v) != nil || v.OrderID != q.OrderID || v.InspectorID != a.IdentityID || v.Revision < 1 || inspection && v.InspectionID != id || !inspection && v.ApplicationID != id {
					readError(c, chain.ErrProtocol)
					return
				}
				if v.Status == "PENDING" && inspection || v.Status == "PENDING_REVIEW" && !inspection {
					items = append(items, gin.H{key: id, "order_id": q.OrderID, "status": v.Status, "revision": v.Revision})
				}
			}
			next := ""
			if more {
				next = ids[len(ids)-1]
			}
			c.JSON(200, gin.H{"items": items, "has_more": more, "next_cursor": next, "scope": "LOCAL_CONFIRMED_CANDIDATES"})
		})
	}
}
