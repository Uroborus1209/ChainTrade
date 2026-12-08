package httpapi

import (
	"cross_border_trade_app/internal/files"
	"errors"
	"github.com/gin-gonic/gin"
	"mime"
	"strconv"
)

func registerFileAccess(g *gin.RouterGroup, s *files.Store) {
	g.GET("/:id/content", func(c *gin.Context) {
		if c.Request.URL.RawQuery != "" {
			invalidRead(c)
			return
		}
		a, _ := Principal(c)
		err := s.WithOwnedContent(c.Request.Context(), a.ID, c.Param("id"), func(u files.Upload, b []byte) error {
			disposition := mime.FormatMediaType("attachment", map[string]string{"filename": u.Name})
			if disposition == "" {
				return files.ErrIntegrity
			}
			c.Header("Content-Disposition", disposition)
			c.Header("Content-Length", strconv.Itoa(len(b)))
			c.Header("Content-Security-Policy", "sandbox; default-src 'none'")
			c.Header("Accept-Ranges", "none")
			c.Data(200, "application/pdf", b)
			return nil
		})
		if errors.Is(err, files.ErrMissing) {
			c.JSON(404, gin.H{"error": "FILE_MISSING"})
			return
		}
		if err != nil {
			fileError(c, err)
		}
	})
	g.GET("/:id/integrity", func(c *gin.Context) {
		if c.Request.URL.RawQuery != "" {
			invalidRead(c)
			return
		}
		a, _ := Principal(c)
		v, e := s.InspectOwned(c.Request.Context(), a.ID, c.Param("id"))
		if e != nil {
			fileError(c, e)
			return
		}
		c.JSON(200, v)
	})
}
