package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	bot "github.com/yi-nology/octopus/sdk/go/botplugin"
)

func TestLanxinSendTextNoSecret(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"code":"0","msg":"success","data":null}`))
	}))
	defer srv.Close()

	resp, err := lanxin{}.Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"webhook_url": srv.URL},
		Message: bot.Message{Content: "蓝信测试 001"},
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	require.Equal(t, "text", body["msgType"])
	require.Equal(t, "蓝信测试 001", body["msgData"].(map[string]any)["text"].(map[string]any)["content"])
	require.NotContains(t, body, "sign")
	require.NotContains(t, body, "timestamp")
}

func TestLanxinSignMatchesOfficialAlgorithm(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"code":"0"}`))
	}))
	defer srv.Close()

	_, err := lanxin{}.Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"webhook_url": srv.URL, "secret": "BEF83B93944FE0094DEF512E711470AD"},
		Message: bot.Message{Content: "signed"},
	})
	require.NoError(t, err)

	ts, _ := strconv.ParseInt(body["timestamp"].(string), 10, 64)
	require.InDelta(t, time.Now().Unix(), ts, 120)

	// 官方算法：key = timestamp+"@"+secret，消息体为空
	mac := hmac.New(sha256.New, []byte(strconv.FormatInt(ts, 10)+"@BEF83B93944FE0094DEF512E711470AD"))
	require.Equal(t, base64.StdEncoding.EncodeToString(mac.Sum(nil)), body["sign"])
}

func TestLanxinJSONPassthrough(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"code":"0"}`))
	}))
	defer srv.Close()

	in := `{"msgType":"linkCard","msgData":{"linkCard":{"title":"发布通知","description":"v1.2.0 已上线"}}}`
	_, err := lanxin{}.Send(context.Background(), bot.SendRequest{
		Config:  map[string]any{"webhook_url": srv.URL},
		Message: bot.Message{Content: in},
	})
	require.NoError(t, err)
	require.Equal(t, "linkCard", body["msgType"])
	require.NotContains(t, body, "sign") // 未配 secret 不加签；透传消息同样允许加签覆盖
}

func TestLanxinValidate(t *testing.T) {
	require.NoError(t, lanxin{}.Validate(map[string]any{"webhook_url": "https://apigw.example/v1/bot/hook/messages/create?hook_token=x"}))
	require.Error(t, lanxin{}.Validate(map[string]any{}))
}

func TestLanxinManifest(t *testing.T) {
	m := lanxin{}.Manifest()
	require.NoError(t, m.Validate())
	require.False(t, m.Capabilities.Receive)
	require.Contains(t, m.SecretFields, "webhook_url")
}
