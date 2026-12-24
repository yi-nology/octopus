package http

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/textproto"
	"testing"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/kernel/clock"
	"github.com/yi-nology/octopus/internal/kernel/id"
	mediamysql "github.com/yi-nology/octopus/internal/modules/media/adapter/mysql"
	mediaapp "github.com/yi-nology/octopus/internal/modules/media/app"
	"github.com/yi-nology/octopus/internal/platform/auth"
	"github.com/yi-nology/octopus/internal/platform/config"
	"github.com/yi-nology/octopus/internal/platform/database"
	"github.com/yi-nology/octopus/internal/platform/httpserver"
	"github.com/yi-nology/octopus/internal/testkit"
)

func newMediaHandler(t *testing.T) *server.Hertz {
	t.Helper()
	db := testkit.NewSQLite(t)
	require.NoError(t, database.Migrate(db, mediamysql.Migrations()))
	a := mediaapp.New(mediamysql.NewRepository(db), id.NewULID(), clock.System{})
	h := httpserver.New(config.ServerConfig{Addr: ":0"})
	h.Use(auth.Middleware(config.AuthConfig{DevUserID: "u1"}))
	New(a).Register(h)
	return h
}

func multipartBody(t *testing.T, field, filename, contentType string, data []byte) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	hdr := make(textproto.MIMEHeader)
	hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, field, filename))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	hdr.Set("Content-Type", contentType)
	part, err := w.CreatePart(hdr)
	require.NoError(t, err)
	_, err = part.Write(data)
	require.NoError(t, err)
	require.NoError(t, w.Close())
	return buf.Bytes(), w.FormDataContentType()
}

func TestMediaUploadDownloadDelete(t *testing.T) {
	h := newMediaHandler(t)

	body, ctype := multipartBody(t, "file", "pic.png", "image/png", []byte("img-bytes"))
	resp := ut.PerformRequest(h.Engine, "POST", "/api/v1/media",
		&ut.Body{Body: bytes.NewReader(body), Len: len(body)},
		ut.Header{Key: "Content-Type", Value: ctype})
	require.Equal(t, 201, resp.Code, resp.Body.String())
	var created struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &created))
	require.NotEmpty(t, created.Data.ID)

	// 下载：attachment + nosniff + 原始字节
	resp = ut.PerformRequest(h.Engine, "GET", "/api/v1/media/"+created.Data.ID, nil)
	require.Equal(t, 200, resp.Code, resp.Body.String())
	require.Equal(t, "img-bytes", resp.Body.String())
	require.Equal(t, "nosniff", string(resp.Header().Peek("X-Content-Type-Options")))
	require.Contains(t, string(resp.Header().Peek("Content-Disposition")), "attachment")

	// 列表
	resp = ut.PerformRequest(h.Engine, "GET", "/api/v1/media", nil)
	require.Equal(t, 200, resp.Code)
	require.Contains(t, resp.Body.String(), `"total":1`)

	// 删除 → 再取 404 包络
	resp = ut.PerformRequest(h.Engine, "DELETE", "/api/v1/media/"+created.Data.ID, nil)
	require.Equal(t, 200, resp.Code, resp.Body.String())
	resp = ut.PerformRequest(h.Engine, "GET", "/api/v1/media/"+created.Data.ID, nil)
	require.Equal(t, 404, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), `"code":"not_found"`)
}

func TestMediaHTMLForcedOctetStream(t *testing.T) {
	h := newMediaHandler(t)
	body, ctype := multipartBody(t, "file", "x.html", "text/html", []byte("<script>alert(1)</script>"))
	resp := ut.PerformRequest(h.Engine, "POST", "/api/v1/media",
		&ut.Body{Body: bytes.NewReader(body), Len: len(body)},
		ut.Header{Key: "Content-Type", Value: ctype})
	require.Equal(t, 201, resp.Code, resp.Body.String())
	var created struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &created))

	resp = ut.PerformRequest(h.Engine, "GET", "/api/v1/media/"+created.Data.ID, nil)
	require.Equal(t, 200, resp.Code)
	require.Equal(t, "application/octet-stream", string(resp.Header().Peek("Content-Type")),
		"html/svg 强制 octet-stream，防存储型 XSS")
	require.Contains(t, resp.Body.String(), "<script>")
}

// 媒体类型大小写/参数不能绕过 html/svg 强制 octet-stream 规则。
func TestMediaHTMLLikeContentTypesNormalized(t *testing.T) {
	h := newMediaHandler(t)
	for _, ct := range []string{"text/html; charset=utf-8", "TEXT/HTML", "image/svg+xml; charset=utf-8"} {
		body, boundary := multipartBody(t, "file", "x.html", ct, []byte("<script>alert(1)</script>"))
		resp := ut.PerformRequest(h.Engine, "POST", "/api/v1/media",
			&ut.Body{Body: bytes.NewReader(body), Len: len(body)},
			ut.Header{Key: "Content-Type", Value: boundary})
		require.Equal(t, 201, resp.Code, resp.Body.String())
		var created struct {
			Data struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &created))

		resp = ut.PerformRequest(h.Engine, "GET", "/api/v1/media/"+created.Data.ID, nil)
		require.Equal(t, 200, resp.Code)
		require.Equal(t, "application/octet-stream", string(resp.Header().Peek("Content-Type")), ct)
	}
}

func TestMediaDownloadUnicodeFilenameDisposition(t *testing.T) {
	h := newMediaHandler(t)
	body, ctype := multipartBody(t, "file", "报告 2026.txt", "text/plain; charset=utf-8", []byte("ok"))
	resp := ut.PerformRequest(h.Engine, "POST", "/api/v1/media",
		&ut.Body{Body: bytes.NewReader(body), Len: len(body)},
		ut.Header{Key: "Content-Type", Value: ctype})
	require.Equal(t, 201, resp.Code, resp.Body.String())
	var created struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &created))

	resp = ut.PerformRequest(h.Engine, "GET", "/api/v1/media/"+created.Data.ID, nil)
	require.Equal(t, 200, resp.Code)
	cd := string(resp.Header().Peek("Content-Disposition"))
	require.Contains(t, cd, "attachment")
	require.Contains(t, cd, "filename*=utf-8''")
	require.NotContains(t, cd, "报告")
}

func TestMediaNotFoundEnvelope(t *testing.T) {
	h := newMediaHandler(t)
	resp := ut.PerformRequest(h.Engine, "GET", "/api/v1/media/01MISSING", nil)
	require.Equal(t, 404, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), `"code":"not_found"`)
}
