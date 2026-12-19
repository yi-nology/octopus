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

func TestTemplateMarketPublishImport(t *testing.T) {
	h := newTestHandler(t)

	// u1 建模板并发布
	resp := performJSON(t, h, "POST", "/api/v1/templates",
		`{"name":"market-tpl","content":"hi {{.name}}","variables":["name"]}`)
	require.Equal(t, 201, resp.Code, resp.Body.String())
	var created struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &created))
	require.NotEmpty(t, created.Data.ID)

	// 未发布前市场无此模板（u2 视角）
	resp = ut.PerformRequest(h.Engine, "GET", "/api/v1/templates?scope=market", nil,
		ut.Header{Key: "X-Auth-User-Id", Value: "u2"})
	require.Equal(t, 200, resp.Code, resp.Body.String())
	require.NotContains(t, resp.Body.String(), "market-tpl")

	// PATCH visibility=public 发布
	resp = performJSON(t, h, "PATCH", "/api/v1/templates/"+created.Data.ID,
		`{"visibility":"public"}`)
	require.Equal(t, 200, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), `"visibility":"public"`)

	// u2 市场可见
	resp = ut.PerformRequest(h.Engine, "GET", "/api/v1/templates?scope=market", nil,
		ut.Header{Key: "X-Auth-User-Id", Value: "u2"})
	require.Equal(t, 200, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), "market-tpl")
	require.Contains(t, resp.Body.String(), `"owner_id":"u1"`)

	// u2 导入 → 复制到自己名下
	resp = ut.PerformRequest(h.Engine, "POST", "/api/v1/templates/import",
		&ut.Body{Body: bytes.NewBufferString(`{"template_id":"` + created.Data.ID + `"}`),
			Len: len(`{"template_id":"` + created.Data.ID + `"}`)},
		ut.Header{Key: "Content-Type", Value: "application/json"},
		ut.Header{Key: "X-Auth-User-Id", Value: "u2"})
	require.Equal(t, 201, resp.Code, resp.Body.String())
	var imported struct {
		Data struct {
			ID      string `json:"id"`
			OwnerID string `json:"owner_id"`
			Name    string `json:"name"`
			Content string `json:"content"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &imported))
	require.Equal(t, "u2", imported.Data.OwnerID)
	require.Equal(t, "market-tpl", imported.Data.Name)
	require.Equal(t, "hi {{.name}}", imported.Data.Content)

	// u2 再导入同名 → 自动加序号
	resp = ut.PerformRequest(h.Engine, "POST", "/api/v1/templates/import",
		&ut.Body{Body: bytes.NewBufferString(`{"template_id":"` + created.Data.ID + `"}`),
			Len: len(`{"template_id":"` + created.Data.ID + `"}`)},
		ut.Header{Key: "Content-Type", Value: "application/json"},
		ut.Header{Key: "X-Auth-User-Id", Value: "u2"})
	require.Equal(t, 201, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), "market-tpl (2)")

	// 模板详情：owner 可见 visibility
	resp = ut.PerformRequest(h.Engine, "GET", "/api/v1/templates/"+created.Data.ID, nil)
	require.Equal(t, 200, resp.Code)
	require.Contains(t, resp.Body.String(), `"visibility":"public"`)
}

func TestTemplateMarketPrivateIsolation(t *testing.T) {
	h := newTestHandler(t)

	// u1 私有模板
	resp := performJSON(t, h, "POST", "/api/v1/templates",
		`{"name":"secret","content":"sshh"}`)
	require.Equal(t, 201, resp.Code, resp.Body.String())
	var created struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &created))

	// u2 市场不可见
	resp = ut.PerformRequest(h.Engine, "GET", "/api/v1/templates?scope=market", nil,
		ut.Header{Key: "X-Auth-User-Id", Value: "u2"})
	require.Equal(t, 200, resp.Code)
	require.NotContains(t, resp.Body.String(), "secret")

	// u2 强行导入私有模板 → 404（不泄露存在性）
	resp = ut.PerformRequest(h.Engine, "POST", "/api/v1/templates/import",
		&ut.Body{Body: bytes.NewBufferString(`{"template_id":"` + created.Data.ID + `"}`),
			Len: len(`{"template_id":"` + created.Data.ID + `"}`)},
		ut.Header{Key: "Content-Type", Value: "application/json"},
		ut.Header{Key: "X-Auth-User-Id", Value: "u2"})
	require.Equal(t, 404, resp.Code, resp.Body.String())

	// 无效 visibility → 400
	resp = performJSON(t, h, "PATCH", "/api/v1/templates/"+created.Data.ID,
		`{"visibility":"everyone"}`)
	require.Equal(t, 400, resp.Code, resp.Body.String())
}

func TestTemplatePartialPatchKeepsDescription(t *testing.T) {
	h := newTestHandler(t)

	resp := performJSON(t, h, "POST", "/api/v1/templates",
		`{"name":"desc-tpl","description":"原描述","content":"hi {{.name}}","variables":["name"]}`)
	require.Equal(t, 201, resp.Code, resp.Body.String())
	var created struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &created))

	// 只 PATCH visibility（前端发布按钮的形态）：描述必须保留
	resp = performJSON(t, h, "PATCH", "/api/v1/templates/"+created.Data.ID, `{"visibility":"public"}`)
	require.Equal(t, 200, resp.Code, resp.Body.String())
	var patched struct {
		Data struct {
			Description string `json:"description"`
			Visibility  string `json:"visibility"`
			Name        string `json:"name"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &patched))
	require.Equal(t, "原描述", patched.Data.Description, "partial PATCH must not wipe description")
	require.Equal(t, "public", patched.Data.Visibility)
	require.Equal(t, "desc-tpl", patched.Data.Name)

	// 显式空串 = 清空
	resp = performJSON(t, h, "PATCH", "/api/v1/templates/"+created.Data.ID, `{"description":""}`)
	require.Equal(t, 200, resp.Code)
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &patched))
	require.Equal(t, "", patched.Data.Description)
	require.Equal(t, "public", patched.Data.Visibility, "visibility untouched by description-only PATCH")
}

func TestTemplateImportSuffixRange(t *testing.T) {
	h := newTestHandler(t)

	resp := performJSON(t, h, "POST", "/api/v1/templates",
		`{"name":"dup","content":"x"}`)
	require.Equal(t, 201, resp.Code)
	var created struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &created))
	resp = performJSON(t, h, "PATCH", "/api/v1/templates/"+created.Data.ID, `{"visibility":"public"}`)
	require.Equal(t, 200, resp.Code)

	importOnce := func() *ut.ResponseRecorder {
		return ut.PerformRequest(h.Engine, "POST", "/api/v1/templates/import",
			&ut.Body{Body: bytes.NewBufferString(`{"template_id":"` + created.Data.ID + `"}`),
				Len: len(`{"template_id":"` + created.Data.ID + `"}`)},
			ut.Header{Key: "Content-Type", Value: "application/json"},
			ut.Header{Key: "X-Auth-User-Id", Value: "importer"})
	}
	// importer 名下：原名 + (2)…(10) 共 10 次成功（回归 off-by-one：(10) 之前从未被尝试）
	for i := 0; i < 10; i++ {
		r := importOnce()
		require.Equal(t, 201, r.Code, "import #%d: %s", i+1, r.Body.String())
	}
	// 第 11 次：全部占位 → 409
	r := importOnce()
	require.Equal(t, 409, r.Code, r.Body.String())
	require.Contains(t, r.Body.String(), "template_name_conflict")
}
