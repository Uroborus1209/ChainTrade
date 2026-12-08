package httpapi

import (
	"crypto/rand"
	"encoding/hex"
	"github.com/gin-gonic/gin"
	"io"
	"log/slog"
	"net/http"
	"time"
)

// 创建 HTTP 服务路由
func New(log *slog.Logger) *gin.Engine { return base(log, "7B") }

func base(log *slog.Logger, phase string) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	_ = r.SetTrustedProxies(nil)
	r.Use(func(c *gin.Context) {
		b := make([]byte, 16)
		if _, e := rand.Read(b); e != nil {
			c.AbortWithStatus(http.StatusInternalServerError)
			return
		}
		id := hex.EncodeToString(b)
		c.Header("X-Request-ID", id)
		c.Header("Cache-Control", "no-store")
		c.Header("X-Content-Type-Options", "nosniff")
		start := time.Now()
		c.Next()
		log.Info("http", "request_id", id, "method", c.Request.Method, "route", c.FullPath(), "status", c.Writer.Status(), "duration_ms", time.Since(start).Milliseconds())
	})
	r.Use(gin.CustomRecoveryWithWriter(io.Discard, func(c *gin.Context, _ interface{}) { c.AbortWithStatusJSON(500, gin.H{"error": "INTERNAL"}) }))
	r.GET("/api/v1/health/live", func(c *gin.Context) { c.JSON(200, gin.H{"status": "ok", "phase": phase, "chain_checked": false}) })
	r.NoRoute(func(c *gin.Context) { c.JSON(404, gin.H{"error": "NOT_FOUND"}) })
	return r
}
