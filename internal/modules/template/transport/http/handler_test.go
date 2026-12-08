package http

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus-v2/internal/kernel/clock"
	"github.com/yi-nology/octopus-v2/internal/kernel/id"
	"github.com/yi-nology/octopus-v2/internal/modules/template/adapter/mysql"
	templateapp "github.com/yi-nology/octopus-v2/internal/modules/template/app"
	"github.com/yi-nology/octopus-v2/internal/platform/auth"
	"github.com/yi-nology/octopus-v2/internal/platform/config"
	"github.com/yi-nology/octopus-v2/internal/platform/database"
	"github.com/yi-nology/octopus-v2/internal/platform/httpserver"
	"github.com/yi-nology/octopus-v2/internal/testkit"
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
