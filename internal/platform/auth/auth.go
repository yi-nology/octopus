package auth

import (
	"context"
	"net/url"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"

	"github.com/yi-nology/octopus/internal/platform/config"
)

type Identity struct {
	UserID   string
	Username string
	Roles    []string
	IsAdmin  bool
}

const identityKey = "octopus.identity"

func Middleware(cfg config.AuthConfig) app.HandlerFunc {
	admins := map[string]bool{}
	for _, r := range cfg.AdminRoleIDs {
		admins[r] = true
	}
	return func(ctx context.Context, c *app.RequestContext) {
		// Path()/PathOriginal()：Hertz/fasthttp 的 Path() 会规范化 .. 与 //，
		// 必须看原始路径（含 percent-encoded 形式）才能拒绝绕过免鉴权前缀的畸形路径。
		path := string(c.Request.URI().Path())
		rawPath := string(c.Request.URI().PathOriginal())
		if isUnnormalizedPath(rawPath) || isUnnormalizedPath(path) {
			reqID, _ := c.Get("request_id")
			c.AbortWithStatusJSON(400, map[string]any{
				"data":       nil,
				"error":      map[string]string{"code": "invalid_argument", "message": "invalid request path"},
				"request_id": reqID,
			})
			return
		}
		if path == "/healthz" || path == "/readyz" || path == "/metrics" ||
			strings.HasPrefix(path, "/api/v1/ingest/") || // token 免身份入口
			strings.HasPrefix(path, "/api/v1/ingest-") || // ntfy/slack 方言入口（注意不能用 /ingest 前缀，会吞掉 /ingests 管理面）
			strings.HasPrefix(path, "/api/v1/ext/") {
			// 探活与免身份接入端点：token 即凭证，无 X-Auth-* 身份
			c.Next(ctx)
			return
		}
		if !strings.HasPrefix(path, "/api/") {
			// 静态资源 / SPA / openapi.yaml 公开：数据面全部在 /api/*（各自强制身份）。
			// 否则无网关注入头的 standalone 部署下管理台首页直接 401。
			c.Next(ctx)
			return
		}
		uid := string(c.Request.Header.Peek("X-Auth-User-Id"))
		if uid == "" {
			uid = cfg.DevUserID
		}
		if uid == "" {
			reqID, _ := c.Get("request_id")
			c.AbortWithStatusJSON(401, map[string]any{
				"data":       nil,
				"error":      map[string]string{"code": "unauthenticated", "message": "missing identity"},
				"request_id": reqID,
			})
			return
		}
		var roles []string
		isAdmin := false
		for _, r := range strings.Split(string(c.Request.Header.Peek("X-Auth-Role-Ids")), ",") {
			r = strings.TrimSpace(r)
			if r == "" {
				continue
			}
			roles = append(roles, r)
			if admins[r] {
				isAdmin = true
			}
		}
		c.Set(identityKey, Identity{
			UserID:   uid,
			Username: string(c.Request.Header.Peek("X-Auth-Username")),
			Roles:    roles,
			IsAdmin:  isAdmin,
		})
		c.Next(ctx)
	}
}

func isUnnormalizedPath(p string) bool {
	if strings.Contains(p, "..") || strings.Contains(p, "//") {
		return true
	}
	decoded, err := url.PathUnescape(p)
	return err == nil && (strings.Contains(decoded, "..") || strings.Contains(decoded, "//"))
}

func From(c *app.RequestContext) Identity {
	v, ok := c.Get(identityKey)
	if !ok {
		return Identity{}
	}
	return v.(Identity)
}
