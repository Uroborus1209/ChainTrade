package httpapi

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"

	"cross_border_trade_app/internal/accounts"
	"cross_border_trade_app/internal/files"
	"github.com/gin-gonic/gin"
)

func fileError(c *gin.Context, e error) {
	var limit *http.MaxBytesError
	switch {
	case errors.Is(e, files.ErrInvalid):
		c.JSON(400, gin.H{"error": "INVALID_FILE"})
	case errors.Is(e, files.ErrTooLarge), errors.As(e, &limit):
		c.JSON(413, gin.H{"error": "FILE_TOO_LARGE"})
	case errors.Is(e, files.ErrNotFound):
		c.JSON(404, gin.H{"error": "UPLOAD_NOT_FOUND"})
	case errors.Is(e, files.ErrBusy):
		c.JSON(503, gin.H{"error": "FILE_CAPACITY_UNAVAILABLE"})
	case errors.Is(e, files.ErrIntegrity):
		c.JSON(409, gin.H{"error": "FILE_INTEGRITY_ERROR"})
	default:
		c.JSON(500, gin.H{"error": "FILE_STORAGE_ERROR"})
	}
}
func RegisterFileUploads(r *gin.Engine, auth *accounts.Auth, s *files.Store, origin string) {
	g := r.Group("/api/v1/files/uploads", OriginGuard(origin), RequireAuth(auth), func(c *gin.Context) {
		a, ok := Principal(c)
		if !ok || a.Role == "ADMIN" {
			c.AbortWithStatusJSON(403, gin.H{"error": "ERR_PERMISSION_DENIED"})
			return
		}
		c.Next()
	})
	g.POST("", func(c *gin.Context) {
		a, _ := Principal(c)
		if c.Request.URL.RawQuery != "" {
			invalidRead(c)
			return
		}
		typ, _, e := mime.ParseMediaType(c.GetHeader("Content-Type"))
		if e != nil || typ != "multipart/form-data" {
			c.JSON(415, gin.H{"error": "MULTIPART_REQUIRED"})
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, files.MaxSize+65536)
		mr, e := c.Request.MultipartReader()
		if e != nil {
			fileError(c, files.ErrInvalid)
			return
		}
		part, e := mr.NextRawPart()
		if e != nil || part.FormName() != "category" || part.FileName() != "" || part.Header.Get("Content-Transfer-Encoding") != "" {
			fileError(c, files.ErrInvalid)
			return
		}
		b, e := io.ReadAll(io.LimitReader(part, 65))
		if e != nil || len(b) == 0 || len(b) > 64 {
			fileError(c, files.ErrInvalid)
			return
		}
		part, e = mr.NextRawPart()
		if e != nil || part.FormName() != "file" || part.Header.Get("Content-Transfer-Encoding") != "" {
			fileError(c, files.ErrInvalid)
			return
		}
		_, params, e := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		name := params["filename"]
		if e != nil || !files.ValidName(name) {
			fileError(c, files.ErrInvalid)
			return
		}
		u, e := s.Save(c.Request.Context(), a.ID, string(b), name, part, func() error {
			_, e := mr.NextRawPart()
			if e != io.EOF {
				return files.ErrInvalid
			}
			return nil
		})
		if e != nil {
			fileError(c, e)
			return
		}
		c.JSON(201, u)
	})
	g.GET("", func(c *gin.Context) {
		a, _ := Principal(c)
		if len(c.Request.URL.RawQuery) > 1024 {
			invalidRead(c)
			return
		}
		v, e := url.ParseQuery(c.Request.URL.RawQuery)
		if e != nil {
			invalidRead(c)
			return
		}
		for k, vs := range v {
			if (k != "page_size" && k != "cursor") || len(vs) != 1 {
				invalidRead(c)
				return
			}
		}
		size := 20
		if v.Has("page_size") {
			if !decimalPage.MatchString(v.Get("page_size")) {
				invalidRead(c)
				return
			}
			size, e = strconv.Atoi(v.Get("page_size"))
			if e != nil || size < 1 || size > 100 {
				invalidRead(c)
				return
			}
		}
		p, e := s.List(c.Request.Context(), a.ID, v.Get("cursor"), size)
		if e != nil {
			fileError(c, e)
			return
		}
		c.JSON(200, p)
	})
	registerFileAccess(g, s)
	g.GET("/:id", func(c *gin.Context) {
		a, _ := Principal(c)
		if c.Request.URL.RawQuery != "" {
			invalidRead(c)
			return
		}
		u, e := s.Get(c.Request.Context(), a.ID, c.Param("id"))
		if e != nil {
			fileError(c, e)
			return
		}
		c.JSON(200, u)
	})
}
