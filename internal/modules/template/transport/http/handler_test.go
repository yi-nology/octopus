package http

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/kernel/clock"
	"github.com/yi-nology/octopus/internal/kernel/id"
	"github.com/yi-nology/octopus/internal/modules/template/adapter/mysql"
	templateapp "github.com/yi-nology/octopus/internal/modules/template/app"
	"github.com/yi-nology/octopus/internal/platform/auth"
	"github.com/yi-nology/octopus/internal/platform/config"
	"github.com/yi-nology/octopus/internal/platform/database"
	"github.com/yi-nology/octopus/internal/platform/httpserver"
	"github.com/yi-nology/octopus/internal/testkit"
)

func newTestHandler(t *testing.T) *server.Hertz {
	t.Helper()
	db := testkit.NewSQLite(t)
	require.NoError(t, database.Migrate(db, mysql.Migrations()))
	repo := mysql.NewRepository(db)
	a := templateapp.New(repo, id.NewULID(), clock.System{})
	h := httpserver.New(config.ServerConfig{Addr: ":0"})
	h.Use(auth.Middleware(config.AuthConfig{DevUserID: "u1"}))
	New(a).Register(h)
	return h
}

func performJSON(t *testing.T, h *server.Hertz, method, path, body string) *ut.ResponseRecorder {
	t.Helper()
	var b *ut.Body
	if body != "" {
		b = &ut.Body{Body: bytes.NewBufferString(body), Len: len(body)}
	}
	return ut.PerformRequest(h.Engine, method, path, b, ut.Header{Key: "Content-Type", Value: "application/json"})
}

func TestTemplateCRUD(t *testing.T) {
	h := newTestHandler(t)
	resp := performJSON(t, h, "POST", "/api/v1/templates",
		`{"name":"deploy","description":"d","content":"# {{.title}}\n{{.body}}","variables":["title","body"]}`)
	require.Equal(t, 201, resp.Code, resp.Body.String())
	var created struct {
		Data struct {
			ID      string `json:"id"`
			Version int    `json:"version"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &created))
	require.NotEmpty(t, created.Data.ID)
	require.Equal(t, 1, created.Data.Version)

	resp = ut.PerformRequest(h.Engine, "GET", "/api/v1/templates", nil)
	require.Equal(t, 200, resp.Code)
	require.Contains(t, resp.Body.String(), `"deploy"`)

	resp = performJSON(t, h, "PATCH", "/api/v1/templates/"+created.Data.ID,
		`{"name":"deploy2","content":"hi {{.name}}","variables":["name"]}`)
	require.Equal(t, 200, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), `"deploy2"`)

	resp = ut.PerformRequest(h.Engine, "GET", "/api/v1/templates/"+created.Data.ID, nil)
	require.Equal(t, 200, resp.Code)
	require.Contains(t, resp.Body.String(), `"version":2`)

	resp = ut.PerformRequest(h.Engine, "DELETE", "/api/v1/templates/"+created.Data.ID, nil)
	require.Equal(t, 200, resp.Code)
	resp = ut.PerformRequest(h.Engine, "GET", "/api/v1/templates/"+created.Data.ID, nil)
	require.Contains(t, resp.Body.String(), `"archived"`)
}

func TestTemplatePreview(t *testing.T) {
	h := newTestHandler(t)

	// 成功渲染
	resp := performJSON(t, h, "POST", "/api/v1/templates/preview",
		`{"content":"你好 {{.name}}","values":{"name":"Murphy"}}`)
	require.Equal(t, 200, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), "你好 Murphy")

	// 缺变量 → 400 包络（missingkey=error）
	resp = performJSON(t, h, "POST", "/api/v1/templates/preview",
		`{"content":"hi {{.missing}}"}`)
	require.Equal(t, 400, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), `"code":"template_render_failed"`)

	// 语法错误 → 400
	resp = performJSON(t, h, "POST", "/api/v1/templates/preview",
		`{"content":"{{ .broken"}`)
	require.Equal(t, 400, resp.Code, resp.Body.String())

	// 空内容 → 400
	resp = performJSON(t, h, "POST", "/api/v1/templates/preview", `{"content":"  "}`)
	require.Equal(t, 400, resp.Code, resp.Body.String())

	// 详情路由不被 preview 路由吞掉（静态/参数共存回归）
	resp = performJSON(t, h, "GET", "/api/v1/templates/01NOPE", "")
	require.Equal(t, 404, resp.Code, resp.Body.String())
}

func TestTemplateExport(t *testing.T) {
	h := newTestHandler(t)

	resp := performJSON(t, h, "POST", "/api/v1/templates",
		`{"name":"export-me","content":"hi {{.name}}","variables":["name"]}`)
	require.Equal(t, 201, resp.Code, resp.Body.String())
	var created struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &created))

	resp = performJSON(t, h, "GET", "/api/v1/templates/"+created.Data.ID+"/export", "")
	require.Equal(t, 200, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), "hi {{.name}}")
	require.Contains(t, string(resp.Header().Peek("Content-Disposition")), "attachment")

	resp = performJSON(t, h, "GET", "/api/v1/templates/01MISSING/export", "")
	require.Equal(t, 404, resp.Code, resp.Body.String())
}
