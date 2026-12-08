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
	"github.com/yi-nology/octopus-v2/internal/modules/channel/adapter/catalog"
	"github.com/yi-nology/octopus-v2/internal/modules/channel/adapter/mysql"
	channelapp "github.com/yi-nology/octopus-v2/internal/modules/channel/app"
	"github.com/yi-nology/octopus-v2/internal/platform/auth"
	"github.com/yi-nology/octopus-v2/internal/platform/config"
	"github.com/yi-nology/octopus-v2/internal/platform/database"
	"github.com/yi-nology/octopus-v2/internal/platform/httpserver"
	"github.com/yi-nology/octopus-v2/internal/testkit"
)

type testCipher struct{}

func (testCipher) Encrypt(p []byte) ([]byte, string, error) {
	return append([]byte("enc:"), p...), "v1", nil
}
func (testCipher) Decrypt(c []byte, _ string) ([]byte, error) { return c[4:], nil }

func newTestHandler(t *testing.T) *server.Hertz {
	t.Helper()
	db := testkit.NewSQLite(t)
	require.NoError(t, database.Migrate(db, mysql.Migrations()))
	repo := mysql.NewRepository(db)
	cat := catalog.NewStatic()
	a := channelapp.New(repo, testCipher{}, cat, id.NewULID(), clock.System{})
	h := httpserver.New(config.ServerConfig{Addr: ":0"})
	h.Use(auth.Middleware(config.AuthConfig{DevUserID: "u1"}))
	New(a, cat).Register(h)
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

func TestBotsAndChannelCRUD(t *testing.T) {
	h := newTestHandler(t)

	resp := ut.PerformRequest(h.Engine, "GET", "/api/v1/bots", nil)
	require.Equal(t, 200, resp.Code)
	require.Contains(t, resp.Body.String(), `"webhook"`)

	resp = performJSON(t, h, "POST", "/api/v1/channels",
		`{"name":"ch","type":"webhook","config":{"url":"https://example.com","secret":"s3"}}`)
	require.Equal(t, 201, resp.Code, resp.Body.String())
	var created struct {
		Data struct {
			ID     string         `json:"id"`
			Config map[string]any `json:"config"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &created))
	require.NotEmpty(t, created.Data.ID)
	require.Equal(t, "******", created.Data.Config["secret"])

	resp = ut.PerformRequest(h.Engine, "GET", "/api/v1/channels/"+created.Data.ID, nil)
	require.Equal(t, 200, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), `"ch"`)

	resp = performJSON(t, h, "PATCH", "/api/v1/channels/"+created.Data.ID,
		`{"name":"ch2","config":{"url":"https://example.com","secret":"******"}}`)
	require.Equal(t, 200, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), `"ch2"`)

	resp = performJSON(t, h, "POST", "/api/v1/channels/"+created.Data.ID+"/test", "")
	require.Equal(t, 200, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), `"valid":true`)

	resp = ut.PerformRequest(h.Engine, "DELETE", "/api/v1/channels/"+created.Data.ID, nil)
	require.Equal(t, 200, resp.Code, resp.Body.String())

	resp = ut.PerformRequest(h.Engine, "GET", "/api/v1/channels/"+created.Data.ID, nil)
	require.Equal(t, 200, resp.Code)
	require.Contains(t, resp.Body.String(), `"archived"`)
}

func TestCreateUnknownType(t *testing.T) {
	h := newTestHandler(t)
	resp := performJSON(t, h, "POST", "/api/v1/channels", `{"name":"x","type":"nope","config":{}}`)
	require.Equal(t, 400, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), `channel_type_unknown`)
}

func TestListChannelsPagination(t *testing.T) {
	h := newTestHandler(t)
	resp := performJSON(t, h, "POST", "/api/v1/channels", `{"name":"ch","type":"webhook","config":{"url":"https://x"}}`)
	require.Equal(t, 201, resp.Code)
	resp = ut.PerformRequest(h.Engine, "GET", "/api/v1/channels?page=1&page_size=10", nil)
	require.Equal(t, 200, resp.Code)
	require.Contains(t, resp.Body.String(), `"pagination":{"page":1,"page_size":10,"total":1}`)
}
