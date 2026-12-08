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
	"strconv"
)

type CustomsQueries interface {
	CustomsRead(context.Context, string, string, chain.CustomsQuery) (json.RawMessage, error)
}
type CustomsService struct {
	IO         InspectionOriginService
	Queries    CustomsQueries
	Files      *files.Store
	Operations operations.Store
}

func customsError(c *gin.Context, e error) {
	var b *chain.BusinessError
	if errors.As(e, &b) {
		switch b.Code {
		case "ERR_CUSTOMS_NOT_FOUND", "ERR_CUSTOMS_APPLICATION_NOT_FOUND", "ERR_CUSTOMS_RELEASE_REQUIRED":
			c.JSON(404, gin.H{"error": b.Code})
			return
		}
	}
	regShipmentError(c, e)
}
func customsQ(c *gin.Context) (chain.CustomsQuery, bool) {
	q := chain.CustomsQuery{OrderID: c.Param("id"), DeclarationID: c.Param("cid"), ApplicationID: c.Param("aid"), ReleaseID: c.Param("rid")}
	if !readID.MatchString(q.OrderID) {
		return q, false
	}
	for _, v := range []string{q.DeclarationID, q.ApplicationID, q.ReleaseID} {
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
func customsPage(q *chain.CustomsQuery, raw, mode string) bool {
	var p chain.InspectionOriginQuery
	if !ioPage(&p, raw, mode) {
		return false
	}
	q.ContractVersion = p.ContractVersion
	q.StartVersion = p.StartVersion
	q.StartRevision = p.StartRevision
	q.Limit = p.Limit
	q.Cursor = p.Cursor
	q.FileHash = p.FileHash
	q.DataHash = p.DataHash
	return true
}
func customsBusinessFile(k files.BusinessKey, f chain.DocumentFile) files.BusinessFile {
	return files.BusinessFile{Key: k, Category: "CUSTOMS_DECLARATION", Name: f.Name, Hash: f.Hash, URI: f.URI}
}
func (s CustomsService) file(ctx context.Context, a accounts.Account, q chain.CustomsQuery) (chain.CustomsFile, files.BusinessFile, error) {
	method := "GetCustomsApplication"
	if q.Version > 0 {
		method = "GetCustomsVersion"
	}
	raw, e := s.Queries.CustomsRead(ctx, a.Username, method, q)
	if e != nil {
		return chain.CustomsFile{}, files.BusinessFile{}, e
	}
	f, e := chain.ParseCustomsFile(raw, q)
	if e != nil {
		return f, files.BusinessFile{}, e
	}
	k := files.BusinessKey{Type: "CUSTOMS_APPLICATION", ID: f.ApplicationID, Version: f.Revision}
	if q.Version > 0 {
		k = files.BusinessKey{Type: "CUSTOMS_VERSION", ID: f.DeclarationID, Version: f.Version}
	}
	return f, customsBusinessFile(k, f.DocumentFile), nil
}
func (s CustomsService) ReferenceStatus(ctx context.Context, a accounts.Account, o operations.Operation) string {
	if !chain.IsCustomsMethod(o.Method) {
		return s.IO.ReferenceStatus(ctx, a, o)
	}
	if o.Outcome != "SUCCESS" {
		return "NOT_CONFIRMED"
	}
	switch o.Method {
	case "CreateCustomsApplication", "UpdateCustomsApplicationDraft", "ApproveCustomsApplication":
		if s.record(ctx, a, o) != nil {
			return "PENDING_RECONCILIATION"
		}
		return "RECORDED"
	}
	return "NOT_REQUIRED"
}
func (s CustomsService) record(ctx context.Context, a accounts.Account, o operations.Operation) error {
	if a.ID != o.AccountID || a.IdentityID != o.IdentityID || !chain.AllowedCustomsMethod(a.Username, o.Method) || o.Outcome != "SUCCESS" || s.Operations.Gateway == nil {
		return files.ErrInvalid
	}
	var r chain.CustomsResult
	var p chain.DocumentFile
	if json.Unmarshal(o.Result, &r) != nil || json.Unmarshal(o.Payload, &p) != nil || r.OrderID != o.BusinessID || r.RequestID != o.RequestID || r.TxID != o.TxID {
		return chain.ErrProtocol
	}
	ev, e := s.Operations.Gateway.Verify(ctx, a.Username, o.TxID, chain.Command{Method: o.Method, BusinessID: o.BusinessID, RequestID: o.RequestID, Payload: o.Payload})
	if e != nil || ev.TxID != o.TxID || ev.Outcome != "SUCCESS" || !config.EqualJSON(ev.Result, o.Result) {
		return chain.ErrUnconfirmed
	}
	var b files.BusinessFile
	var at int64
	if o.Method == "ApproveCustomsApplication" {
		q := chain.CustomsQuery{OrderID: r.OrderID, DeclarationID: r.EntityID, Version: r.Version}
		f, bf, e := s.file(ctx, a, q)
		if e != nil || f.DataHash != r.EntityDataHash || f.ContractVersion != r.ContractVersion {
			return chain.ErrUnconfirmed
		}
		b = bf
		at = f.ApprovedAt
		if at == 0 {
			at = f.CreatedAt
		}
	} else {
		q := chain.CustomsQuery{OrderID: r.OrderID, ApplicationID: r.ApplicationID, StartRevision: r.ApplicationRevision, Limit: 1}
		v, e := s.Queries.CustomsRead(ctx, a.Username, "GetCustomsHistory", q)
		var page struct {
			Items []struct {
				TxID        string `json:"tx_id"`
				RequestID   string `json:"request_id"`
				Action      string `json:"action"`
				OperatorID  string `json:"operator_id"`
				NewDataHash string `json:"new_data_hash"`
				Revision    int64  `json:"revision"`
				Timestamp   int64  `json:"timestamp"`
			} `json:"items"`
		}
		if e != nil || json.Unmarshal(v, &page) != nil || len(page.Items) != 1 {
			return chain.ErrUnconfirmed
		}
		h := page.Items[0]
		if h.TxID != o.TxID || h.RequestID != o.RequestID || h.Action != o.Method || h.OperatorID != a.IdentityID || h.NewDataHash != r.ApplicationDataHash || h.Revision != r.ApplicationRevision {
			return chain.ErrUnconfirmed
		}
		at = h.Timestamp
		b = customsBusinessFile(files.BusinessKey{Type: "CUSTOMS_APPLICATION", ID: r.ApplicationID, Version: r.ApplicationRevision}, p)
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
func RegisterCustoms(r *gin.Engine, auth *accounts.Auth, s CustomsService, origin string) {
	g := r.Group("/api/v1/orders/:id", OriginGuard(origin), RequireAuth(auth))
	for _, spec := range []struct{ path, method, mode string }{{"/customs-applications", "ListCustomsApplications", "cursor"}, {"/customs-applications/:aid", "GetCustomsApplication", ""}, {"/customs-applications/:aid/history", "GetCustomsHistory", "start_revision"}, {"/customs", "GetCustomsByOrder", "contract_version"}, {"/customs/:cid", "GetCustomsDeclaration", ""}, {"/customs/:cid/versions", "ListCustomsVersions", "start_version"}, {"/customs/:cid/versions/:version", "GetCustomsVersion", ""}, {"/customs/:cid/history", "GetCustomsHistory", "start_revision"}, {"/customs/:cid/versions/:version/verify-hash", "VerifyCustomsHash", "hash"}, {"/customs-release", "GetCustomsRelease", ""}, {"/customs-release/:rid", "GetCustomsRelease", ""}, {"/fulfillment", "GetTradeFulfillmentStatus", ""}} {
		spec := spec
		g.GET(spec.path, func(c *gin.Context) {
			a, _ := Principal(c)
			if !chain.CustomsReader(a.Username, spec.method) {
				denyRead(c)
				return
			}
			q, ok := customsQ(c)
			if !ok || !customsPage(&q, c.Request.URL.RawQuery, spec.mode) {
				invalidRead(c)
				return
			}
			raw, e := s.Queries.CustomsRead(c.Request.Context(), a.Username, spec.method, q)
			if e != nil {
				customsError(c, e)
				return
			}
			if !json.Valid(raw) {
				readError(c, chain.ErrProtocol)
				return
			}
			c.Data(200, "application/json; charset=utf-8", raw)
		})
	}
	for _, spec := range []struct{ verb, path, method string }{{"POST", "/customs-applications", "CreateCustomsApplication"}, {"PUT", "/customs-applications/:aid/draft", "UpdateCustomsApplicationDraft"}, {"POST", "/customs-applications/:aid/submit", "SubmitCustomsApplication"}, {"POST", "/customs-applications/:aid/withdraw", "WithdrawCustomsApplication"}, {"POST", "/customs-applications/:aid/approve", "ApproveCustomsApplication"}, {"POST", "/customs-applications/:aid/reject", "RejectCustomsApplication"}, {"POST", "/customs/:cid/release", "ReleaseCustoms"}} {
		spec := spec
		g.Handle(spec.verb, spec.path, func(c *gin.Context) {
			a, _ := Principal(c)
			if !chain.AllowedCustomsMethod(a.Username, spec.method) {
				denyRead(c)
				return
			}
			if s.Operations.Gateway == nil || !s.Operations.Gateway.Enabled() {
				writeOperationError(c, chain.ErrWritesDisabled)
				return
			}
			q, ok := customsQ(c)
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
			entity := q.ApplicationID
			if spec.method == "ReleaseCustoms" {
				entity = q.DeclarationID
			}
			req, p, e := orderinput.BuildCustoms(spec.method, q.OrderID, entity, raw, func(id string) (orderinput.PDF, error) {
				u, e := s.Files.ResolveUpload(ctx, a.ID, id, "CUSTOMS_DECLARATION")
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
				if spec.method == "ApproveCustomsApplication" || spec.method == "SubmitCustomsApplication" {
					f, b, e := s.file(ctx, a, q)
					if e != nil {
						customsError(c, e)
						return
					}
					var rev struct {
						Expected int64 `json:"expected_revision"`
					}
					if json.Unmarshal(p, &rev) != nil || f.Revision != rev.Expected {
						c.JSON(409, gin.H{"error": "ERR_REVISION_CONFLICT"})
						return
					}
					iv, e := s.Files.InspectBusiness(ctx, a.ID, b.Key, func(_ context.Context, owner int64, k files.BusinessKey) (files.BusinessFile, error) {
						if owner != a.ID || k != b.Key {
							return files.BusinessFile{}, files.ErrInvalid
						}
						return b, nil
					})
					if e != nil {
						customsError(c, e)
						return
					}
					if iv.Status != "MATCH" {
						customsError(c, files.ErrIntegrity)
						return
					}
				}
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
	}
	for _, base := range []string{"/customs-applications/:aid", "/customs/:cid/versions/:version"} {
		for _, content := range []bool{true, false} {
			content := content
			path := base + "/integrity"
			if content {
				path = base + "/file"
			}
			g.GET(path, func(c *gin.Context) {
				a, _ := Principal(c)
				if !chain.CustomsReader(a.Username, "GetCustomsVersion") {
					denyRead(c)
					return
				}
				q, ok := customsQ(c)
				if !ok || c.Request.URL.RawQuery != "" {
					invalidRead(c)
					return
				}
				ctx := c.Request.Context()
				_, b, e := s.file(ctx, a, q)
				if e != nil {
					customsError(c, e)
					return
				}
				lookup := func(_ context.Context, owner int64, k files.BusinessKey) (files.BusinessFile, error) {
					if owner != a.ID || k != b.Key {
						return files.BusinessFile{}, files.ErrInvalid
					}
					return b, nil
				}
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
						customsError(c, e)
					}
					return
				}
				v, e := s.Files.InspectBusiness(ctx, a.ID, b.Key, lookup)
				if e != nil {
					customsError(c, e)
					return
				}
				c.JSON(200, v)
			})
		}
	}
	g.GET("/regulatory/customs-applications", func(c *gin.Context) {
		a, _ := Principal(c)
		if a.Role != "CUSTOMS" {
			denyRead(c)
			return
		}
		q, ok := customsQ(c)
		if !ok || !customsPage(&q, c.Request.URL.RawQuery, "cursor") || q.ContractVersion != 0 {
			invalidRead(c)
			return
		}
		ctx := c.Request.Context()
		rows, e := s.Operations.DB.QueryContext(ctx, `SELECT DISTINCT json_extract(CAST(payload AS TEXT),'$.application_id') AS entity FROM operations WHERE method='CreateCustomsApplication' AND outcome='SUCCESS' AND business_id=? AND json_extract(CAST(payload AS TEXT),'$.customs_id')=? AND entity>? ORDER BY entity LIMIT ?`, q.OrderID, a.IdentityID, q.Cursor, q.Limit+1)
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
			one := chain.CustomsQuery{OrderID: q.OrderID, ApplicationID: id}
			raw, e := s.Queries.CustomsRead(ctx, a.Username, "GetCustomsApplication", one)
			if e != nil {
				var b *chain.BusinessError
				if errors.As(e, &b) && (b.Code == "ERR_PERMISSION_DENIED" || b.Code == "ERR_ORDER_NOT_FOUND" || b.Code == "ERR_TRADE_REGULATORY_ACCESS_REQUIRED" || b.Code == "ERR_CUSTOMS_APPLICATION_NOT_FOUND") {
					continue
				}
				customsError(c, e)
				return
			}
			f, e := chain.ParseCustomsFile(raw, one)
			if e != nil || f.CustomsID != a.IdentityID {
				readError(c, chain.ErrProtocol)
				return
			}
			if f.Status == "PENDING_REVIEW" {
				items = append(items, gin.H{"application_id": id, "order_id": q.OrderID, "status": f.Status, "revision": f.Revision})
			}
		}
		next := ""
		if more {
			next = ids[len(ids)-1]
		}
		c.JSON(200, gin.H{"items": items, "has_more": more, "next_cursor": next, "scope": "LOCAL_CONFIRMED_CANDIDATES"})
	})
}
