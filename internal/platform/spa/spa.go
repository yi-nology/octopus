// Package spa 内嵌 SPA 托管：静态资源直出 + history 回退（非 API/健康路径 → index.html）。
package spa

import (
	"context"
	"io/fs"
	"path"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"

	kerrors "github.com/yi-nology/octopus/internal/kernel/errors"
	"github.com/yi-nology/octopus/internal/platform/httpserver"
	web "github.com/yi-nology/octopus/web"
)

var (
	sub     fs.FS
	initErr error
)

func init() {
	sub, initErr = fs.Sub(web.Dist, "dist")
}

// contentType 按扩展名给响应类型（覆盖前端产物会用到的类型）。
var contentTypes = map[string]string{
	".html":  "text/html; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".svg":   "image/svg+xml",
	".png":   "image/png",
	".ico":   "image/x-icon",
	".woff":  "font/woff",
	".woff2": "font/woff2",
	".json":  "application/json; charset=utf-8",
	".map":   "application/json; charset=utf-8",
}

// Handler SPA 托管：/assets/* 直出，其余非 API/健康路径回 index.html。
func Handler() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		if initErr != nil {
			c.SetStatusCode(500)
			c.WriteString("frontend embed broken: " + initErr.Error())
			return
		}
		urlPath := string(c.Request.URI().Path())
		if isAPIPath(urlPath) {
			// NoRoute 下的 API 路径：统一 JSON 包络 404（而非 Hertz 默认纯文本）
			httpserver.Fail(c, kerrors.New(kerrors.CodeNotFound, "route not found"))
			return
		}
		// 路径安全清洗（防 ../ 穿越；embed.FS 本身也拒绝非法路径）
		clean := path.Clean("/" + urlPath)

		if clean != "/" {
			if data, err := fs.ReadFile(sub, clean[1:]); err == nil {
				if ext := path.Ext(clean); contentTypes[ext] != "" {
					c.SetContentType(contentTypes[ext])
				}
				// 带 hash 的产物永久缓存
				if strings.Contains(clean, "/assets/") {
					c.Response.Header.Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				c.SetStatusCode(200)
				c.Write(data)
				return
			}
			// 缺失的构建产物不能回退 index.html（否则浏览器把 HTML 当 JS/CSS 执行，
			// 缓存层还会放大问题）；明确 404 纯文本，不占用 API 包络。
			if strings.HasPrefix(clean, "/assets/") {
				c.SetContentType("text/plain; charset=utf-8")
				c.SetStatusCode(404)
				c.WriteString("asset not found")
				return
			}
		}
		// history 回退 → index.html
		data, err := fs.ReadFile(sub, "index.html")
		if err != nil {
			c.SetStatusCode(404)
			c.WriteString("frontend not built; run: cd frontend && pnpm build")
			return
		}
		c.SetContentType("text/html; charset=utf-8")
		c.SetStatusCode(200)
		c.Write(data)
	}
}

func isAPIPath(urlPath string) bool {
	return strings.HasPrefix(urlPath, "/api/") ||
		urlPath == "/healthz" || urlPath == "/readyz" || urlPath == "/metrics"
}
