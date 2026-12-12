package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	bot "github.com/yi-nology/octopus/sdk/go/botplugin"
)

func TestFeishuAppValidate(t *testing.T) {
	require.NoError(t, (&feishuApp{}).Validate(map[string]any{
		"app_id": "id", "app_secret": "s", "receive_id": "r",
	}))
	require.NoError(t, (&feishuApp{}).Validate(map[string]any{
		"app_id": "id", "app_secret": "s", "receive_id": "r", "receive_id_type": "open_id",
	}))
	require.Error(t, (&feishuApp{}).Validate(nil))
	require.Error(t, (&feishuApp{}).Validate(map[string]any{
		"app_id": "id", "app_secret": "s", "receive_id": "r", "receive_id_type": "bad",
	}))
}

func TestIsFeishuCardJSON(t *testing.T) {
	require.True(t, isFeishuCardJSON(`{"type":"interactive","elements":[]}`))
	require.True(t, isFeishuCardJSON(`{"elements":[{"tag":"div"}]}`))
	require.False(t, isFeishuCardJSON(`{"content":"plain"}`))
	require.False(t, isFeishuCardJSON(`not json`))
}

func TestFeishuSendMediaImage(t *testing.T) {
	var msgType, msgContent string
	var uploadedName string
	var uploadedBytes []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/open-apis/auth/v3/tenant_access_token"):
			_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"tok","expire":7200}`))
		case r.URL.Path == "/open-apis/im/v1/images":
			require.Equal(t, "message", r.URL.Query().Get("type"))
			require.NoError(t, r.ParseMultipartForm(1<<20))
			require.Equal(t, "message", r.FormValue("image_type"))
			require.Equal(t, "stream", r.FormValue("file_type"))
			f, fh, err := r.FormFile("file")
			require.NoError(t, err)
			defer f.Close()
			uploadedName = fh.Filename
			uploadedBytes, _ = io.ReadAll(f)
			_, _ = w.Write([]byte(`{"code":0,"data":{"image_key":"img_v3_abc123"}}`))
		case r.URL.Path == "/open-apis/im/v1/messages":
			var body struct {
				MsgType string `json:"msg_type"`
				Content string `json:"content"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			msgType, msgContent = body.MsgType, body.Content
			_, _ = w.Write([]byte(`{"code":0}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	orig := feishuAPIBase
	feishuAPIBase = srv.URL
	defer func() { feishuAPIBase = orig }()

	raw := []byte("feishu-img")
	resp, err := (&feishuApp{}).Send(context.Background(), bot.SendRequest{
		Config: map[string]any{
			"app_id": "a", "app_secret": "s",
			"receive_id": "oc_1", "receive_id_type": "chat_id",
		},
		Message: bot.Message{Metadata: map[string]any{
			"media_base64": base64.StdEncoding.EncodeToString(raw),
			"media_name":   "pic.png",
		}},
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	require.Equal(t, "pic.png", uploadedName)
	require.Equal(t, raw, uploadedBytes)
	require.Equal(t, "image", msgType)
	require.Contains(t, msgContent, "img_v3_abc123")
}
