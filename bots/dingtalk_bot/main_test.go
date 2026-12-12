package main

import (
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	bot "github.com/yi-nology/octopus/sdk/go/botplugin"
)

// TestDingTalkSign 签名算法钉子：同参稳定、异参发散、输出为标准 base64(sha256)。
func TestDingTalkSign(t *testing.T) {
	got := dingtalkSign("1700000000000", "SEC123")
	require.Len(t, got, 44)
	require.Equal(t, got, dingtalkSign("1700000000000", "SEC123"))
	require.NotEqual(t, got, dingtalkSign("1700000000001", "SEC123"))
	require.NotEqual(t, got, dingtalkSign("1700000000000", "SEC456"))
}

func TestDingTalkValidate(t *testing.T) {
	require.NoError(t, dingtalk{}.Validate(map[string]any{"access_token": "t"}))
	require.NoError(t, dingtalk{}.Validate(map[string]any{
		"access_token": "t", "msg_type": "markdown",
	}))
	require.Error(t, dingtalk{}.Validate(nil))
	require.Error(t, dingtalk{}.Validate(map[string]any{"access_token": "t", "msg_type": "bad"}))
}

func TestDingTalkBizErrorIsTerminal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errcode":310000,"errmsg":"keyword not found"}`))
	}))
	defer srv.Close()

	orig := dingtalkAPIBase
	dingtalkAPIBase = srv.URL
	defer func() { dingtalkAPIBase = orig }()

	res, err := dingtalk{}.Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"access_token": "t"},
		Message: bot.Message{Content: "hi"},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "keyword not found")
	require.Equal(t, 400, res.StatusCode, "biz rejection must be terminal (non-retryable)")
	require.Contains(t, res.Body, "310000")
}

func TestDingTalkBizSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	defer srv.Close()

	orig := dingtalkAPIBase
	dingtalkAPIBase = srv.URL
	defer func() { dingtalkAPIBase = orig }()

	res, err := dingtalk{}.Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"access_token": "t"},
		Message: bot.Message{Content: "hi"},
	})
	require.NoError(t, err)
	require.Equal(t, 200, res.StatusCode)
}

func TestDingTalkSendMediaImage(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	defer srv.Close()

	orig := dingtalkAPIBase
	dingtalkAPIBase = srv.URL
	defer func() { dingtalkAPIBase = orig }()

	raw := []byte("img-bytes")
	_, err := dingtalk{}.Send(context.Background(), bot.SendRequest{
		Config: map[string]any{"access_token": "t"},
		Message: bot.Message{Metadata: map[string]any{
			"media_base64": base64.StdEncoding.EncodeToString(raw),
			"media_name":   "a.png",
		}},
	})
	require.NoError(t, err)
	require.Equal(t, "image", body["msgtype"])
	img := body["image"].(map[string]any)
	require.Equal(t, base64.StdEncoding.EncodeToString(raw), img["base64"])
	sum := md5.Sum(raw)
	require.Equal(t, hex.EncodeToString(sum[:]), img["md5"], "md5 必须是原始字节的摘要")
}
