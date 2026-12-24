// Package middleware API-Key 使用面鉴权：剥伪造 X-Auth 头 → 常数时间哈希比对
// → 按 key 令牌桶限流 → 注入 key 归属人身份。
package middleware

import (
	"context"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"

	kerrors "github.com/yi-nology/octopus/internal/kernel/errors"
	apikeyapp "github.com/yi-nology/octopus/internal/modules/apikey/app"
	"github.com/yi-nology/octopus/internal/modules/apikey/domain"
	"github.com/yi-nology/octopus/internal/platform/auth"
	"github.com/yi-nology/octopus/internal/platform/httpserver"
	"github.com/yi-nology/octopus/internal/platform/keyedlimiter"
)

type APIKeyAuth struct {
	app     *apikeyapp.App
	limiter *keyedlimiter.Registry[string]
}

func New(a *apikeyapp.App, limiter *keyedlimiter.Registry[string]) *APIKeyAuth {
	return &APIKeyAuth{app: a, limiter: limiter}
}

// Middleware Hertz 每路由中间件。
func (m *APIKeyAuth) Middleware() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		// 1) skip_auth 路径客户端可伪造 X-Auth-*，必须在注入身份前清场
		c.Request.Header.Del("X-Auth-User-Id")
		c.Request.Header.Del("X-Auth-Username")
		c.Request.Header.Del("X-Auth-Role-Ids")
		c.Request.Header.Del("X-Auth-MCP")
		c.Request.Header.Del("X-Auth-Signature")
		c.Request.Header.Del("X-Auth-Timestamp")

		raw := credentialFrom(c)
		if raw == "" {
			httpserver.Fail(c, domain.ErrInvalidKey)
			c.Abort()
			return
		}
		authn, err := m.app.Authenticate(ctx, raw)
		if err != nil {
			httpserver.Fail(c, err)
			c.Abort()
			return
		}
		// 2) 按 key 限流
		if m.limiter != nil {
			if wait, ok := m.limiter.AllowWithRetryAfter(authn.PublicID, authn.RateLimit); !ok {
				c.Header("Retry-After", itoa(wait))
				httpserver.Fail(c, kerrors.New(kerrors.CodeRateLimited, "api key rate limited"))
				c.Abort()
				return
			}
		}
		// 3) 注入 key 归属人身份（下游 scope 逻辑零改动）
		c.Set("octopus.identity", auth.Identity{UserID: authn.OwnerID})
		m.app.TouchKey(ctx, authn.PublicID)
		c.Next(ctx)
	}
}

// credentialFrom X-API-Key 头优先，其次 Bearer ok_…（scheme 大小写不敏感；
// 空白 X-API-Key 不得挡住后续合法 Authorization）。
func credentialFrom(c *app.RequestContext) string {
	if v := strings.TrimSpace(string(c.Request.Header.Peek("X-API-Key"))); v != "" {
		return v
	}
	authorization := strings.TrimSpace(string(c.Request.Header.Peek("Authorization")))
	if len(authorization) > 7 && strings.EqualFold(authorization[:7], "Bearer ") {
		token := strings.TrimSpace(authorization[7:])
		if strings.HasPrefix(token, domain.KeyPrefix) {
			return token
		}
	}
	return ""
}

func itoa(v int) string {
	if v <= 0 {
		return "1"
	}
	digits := []byte{}
	for v > 0 {
		digits = append([]byte{byte('0' + v%10)}, digits...)
		v /= 10
	}
	return string(digits)
}
