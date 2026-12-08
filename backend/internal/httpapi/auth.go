package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"cross_border_trade_app/internal/accounts"
	"github.com/gin-gonic/gin"
)

const SessionCookie = "ct_session"
const CSRFCookie = "ct_csrf"
const CSRFHeader = "X-CSRF-Token"
const principalKey = "chaintrade.principal"

// 校验请求来源，防止跨域访问及 DNS 重绑定
func OriginGuard(origin string) gin.HandlerFunc {
	u, _ := url.Parse(origin)
	return func(c *gin.Context) {
		h := c.Request.Header.Values("Origin")
		safe := c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead
		if u == nil || c.Request.Host != u.Host || len(h) > 1 || (len(h) == 1 && h[0] != origin) || (!safe && len(h) != 1) || c.GetHeader("Sec-Fetch-Site") == "cross-site" {
			c.AbortWithStatusJSON(403, gin.H{"error": "ORIGIN_DENIED"})
			return
		}
		c.Next()
	}
}
func errorReply(c *gin.Context, e error) {
	code := 500
	name := "INTERNAL"
	switch {
	case errors.Is(e, accounts.ErrCredentials):
		code = 401
		name = "INVALID_CREDENTIALS"
	case errors.Is(e, accounts.ErrSession):
		code = 401
		name = "SESSION_INVALID"
	case errors.Is(e, accounts.ErrCSRF):
		code = 403
		name = "CSRF_DENIED"
	case errors.Is(e, accounts.ErrRate):
		code = 429
		name = "LOGIN_LIMITED"
		c.Header("Retry-After", "300")
	case errors.Is(e, accounts.ErrChainUnavailable):
		code = 503
		name = "CHAIN_UNAVAILABLE"
	}
	c.AbortWithStatusJSON(code, gin.H{"error": name})
}
func cookie(c *gin.Context, name string) string {
	v, e := c.Request.Cookie(name)
	if e != nil {
		return ""
	}
	return v.Value
}
func proof(c *gin.Context) string {
	h := c.Request.Header.Values(CSRFHeader)
	if len(h) != 1 || h[0] != cookie(c, CSRFCookie) {
		return ""
	}
	return h[0]
}
func setCookies(c *gin.Context, token, csrf string, age int) {
	for _, x := range []struct {
		name, value string
		httpOnly    bool
	}{{SessionCookie, token, true}, {CSRFCookie, csrf, false}} {
		http.SetCookie(c.Writer, &http.Cookie{Name: x.name, Value: x.value, Path: "/", MaxAge: age, HttpOnly: x.httpOnly, SameSite: http.SameSiteStrictMode, Secure: false})
	}
}
func publicAccount(a accounts.Account) gin.H {
	return gin.H{"username": a.Username, "role": a.Role, "identity_id": a.IdentityID}
}

// 校验登录身份及受保护路由权限
func RequireAuth(a *accounts.Auth) gin.HandlerFunc {
	return func(c *gin.Context) {
		unsafe := c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead
		v, e := a.Authenticate(c.Request.Context(), cookie(c, SessionCookie), proof(c), unsafe)
		if e != nil {
			errorReply(c, e)
			return
		}
		c.Set(principalKey, v)
		c.Next()
	}
}
func Principal(c *gin.Context) (accounts.Account, bool) {
	v, ok := c.Get(principalKey)
	if !ok {
		return accounts.Account{}, false
	}
	a, ok := v.(accounts.Account)
	return a, ok
}
func NewAuthenticated(log *slog.Logger, a *accounts.Auth, origin string) *gin.Engine {
	r := base(log, "7C")
	g := r.Group("/api/v1/auth", OriginGuard(origin))
	g.POST("/login", func(c *gin.Context) {
		typ, _, e := mime.ParseMediaType(c.GetHeader("Content-Type"))
		if e != nil || typ != "application/json" {
			c.JSON(415, gin.H{"error": "JSON_REQUIRED"})
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
		var req struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		d := json.NewDecoder(c.Request.Body)
		d.DisallowUnknownFields()
		if e = d.Decode(&req); e != nil || d.Decode(new(any)) != io.EOF || len(req.Username) > 32 || len(req.Password) > 256 || strings.ContainsRune(req.Username, 0) {
			c.JSON(400, gin.H{"error": "INVALID_ARGUMENT"})
			return
		}
		p := []byte(req.Password)
		req.Password = ""
		defer clear(p)
		v, e := a.Login(c.Request.Context(), req.Username, p, cookie(c, SessionCookie))
		if e != nil {
			errorReply(c, e)
			return
		}
		setCookies(c, v.Token, v.CSRF, int(accounts.AbsoluteSeconds))
		c.JSON(200, publicAccount(v.Account))
	})
	g.GET("/session", RequireAuth(a), func(c *gin.Context) {
		v, ok := Principal(c)
		if !ok {
			c.JSON(500, gin.H{"error": "INTERNAL"})
			return
		}
		c.JSON(200, publicAccount(v))
	})
	g.POST("/logout", func(c *gin.Context) {
		e := a.Logout(c.Request.Context(), cookie(c, SessionCookie), proof(c))
		if e != nil {
			if errors.Is(e, accounts.ErrSession) {
				setCookies(c, "", "", -1)
			}
			errorReply(c, e)
			return
		}
		setCookies(c, "", "", -1)
		c.Status(204)
	})
	return r
}
