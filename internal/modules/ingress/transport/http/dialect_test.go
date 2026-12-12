package http

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/modules/ingress/domain"
)

// createIngest 建一个 source=generic、单目标通道的接入端点，返回明文 token。
func createIngest(t *testing.T, h *harness) string {
	t.Helper()
	resp := performJSON(t, h.h, "POST", "/api/v1/ingests",
		`{"name":"generic-1","source":"generic","config":{"targets":["01JC1"]}}`)
	require.Equal(t, 201, resp.Code, resp.Body.String())
	var created struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &created))
	require.NotEmpty(t, created.Data.Token)
	return created.Data.Token
}

func TestNtfyDialectEndToEnd(t *testing.T) {
	h := newHarness(t, 120, 20)
	token := createIngest(t, h)

	// ntfy 客户端形态：PUT + 头 + 纯文本体
	resp := ut.PerformRequest(h.h.Engine, "PUT", "/api/v1/ingest-ntfy/"+token,
		&ut.Body{Body: bytes.NewBufferString("disk usage 95% on node-1"), Len: 26},
		ut.Header{Key: "Title", Value: "磁盘告警"},
		ut.Header{Key: "Priority", Value: "5"},
		ut.Header{Key: "Tags", Value: "rotating_light"})
	require.Equal(t, 202, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), `"delivered":1`)

	// JSON 发布格式（ntfy application/json）
	resp = performJSON(t, h.h, "POST", "/api/v1/ingest-ntfy/"+token,
		`{"title":"发布完成","message":"v1.2.0","priority":3,"tags":["rocket"]}`)
	require.Equal(t, 202, resp.Code, resp.Body.String())

	// 空消息 → 400
	resp = ut.PerformRequest(h.h.Engine, "POST", "/api/v1/ingest-ntfy/"+token,
		&ut.Body{Body: bytes.NewBufferString("   "), Len: 3})
	require.Equal(t, 400, resp.Code, resp.Body.String())
}

func TestSlackDialectEndToEnd(t *testing.T) {
	h := newHarness(t, 120, 20)
	token := createIngest(t, h)

	resp := performJSON(t, h.h, "POST", "/api/v1/ingest-slack/"+token,
		`{"text":"deploy finished ✅","username":"ci-bot","channel":"#deploys"}`)
	require.Equal(t, 202, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), `"delivered":1`)

	// blocks-only 载荷：抽取文本块
	resp = performJSON(t, h.h, "POST", "/api/v1/ingest-slack/"+token,
		`{"blocks":[{"type":"section","text":{"type":"mrkdwn","text":"*incident* 502 spike"}}]}`)
	require.Equal(t, 202, resp.Code, resp.Body.String())

	resp = performJSON(t, h.h, "POST", "/api/v1/ingest-slack/"+token, `{"username":"x"}`)
	require.Equal(t, 400, resp.Code, resp.Body.String())
}

func TestGenericIngestPlainTextAndJSON(t *testing.T) {
	h := newHarness(t, 120, 20)
	token := createIngest(t, h)

	// JSON 事件
	resp := performJSON(t, h.h, "POST", "/api/v1/ingest/"+token,
		`{"title":"证书到期","message":"3 天后过期","severity":"warning"}`)
	require.Equal(t, 202, resp.Code, resp.Body.String())

	// 纯文本事件
	resp = ut.PerformRequest(h.h.Engine, "POST", "/api/v1/ingest/"+token,
		&ut.Body{Body: bytes.NewBufferString("plain text event"), Len: 17},
		ut.Header{Key: "Content-Type", Value: "text/plain"})
	require.Equal(t, 202, resp.Code, resp.Body.String())
}

func TestTranslateNtfyPriorityAndSeverity(t *testing.T) {
	c := app.NewContext(0)
	c.Request.Header.Set("Priority", "5")
	c.Request.Header.Set("Tags", "rotating_light,green_circle")
	c.Request.Header.Set("Title", "高优先级")
	c.Request.SetBody([]byte("boom"))
	ev, err := translateNtfy(c)
	require.NoError(t, err)
	require.Equal(t, "ntfy", ev.Source)
	require.Equal(t, "critical", ev.Severity, "priority=5 与 rotating_light 都指向 critical")
	require.Equal(t, "高优先级", ev.Title)
	require.Equal(t, "rotating_light,green_circle", ev.Labels["tags"])
	require.Equal(t, "boom", ev.Vars["message"])
	require.Empty(t, ev.Fingerprint, "留空交给 HandleEvent 兜底")
}

func TestTranslateNtfyJSONResolved(t *testing.T) {
	c := app.NewContext(0)
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.SetBody([]byte(`{"message":"recovered","status":"resolved","priority":1}`))
	ev, err := translateNtfy(c)
	require.NoError(t, err)
	require.Equal(t, domain.StatusResolved, ev.Status)
	require.Empty(t, ev.Severity)
	require.Equal(t, "recovered", ev.Title, "无 title 时取消息首行")
}

func TestTranslateSlackTextAndBlocks(t *testing.T) {
	c := app.NewContext(0)
	c.Request.SetBody([]byte(`{"text":"hello","username":"bot","channel":"#general"}`))
	ev, err := translateSlack(c)
	require.NoError(t, err)
	require.Equal(t, "slack", ev.Source)
	require.Equal(t, "bot", ev.Title)
	require.Equal(t, "#general", ev.Labels["channel"])
	require.Equal(t, "hello", ev.Vars["message"])

	c2 := app.NewContext(0)
	c2.Request.SetBody([]byte(`{"blocks":[{"type":"section","text":{"type":"mrkdwn","text":"block text"}}]}`))
	ev2, err := translateSlack(c2)
	require.NoError(t, err)
	require.Equal(t, "block text", ev2.Vars["message"])
	require.Equal(t, "Slack", ev2.Title)
}
