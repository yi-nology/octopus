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

func TestTranslateNtfyJSONContentTypeCaseInsensitive(t *testing.T) {
	c := app.NewContext(0)
	c.Request.Header.Set("Content-Type", "Application/JSON; charset=utf-8")
	c.Request.SetBody([]byte(`{"title":"T","message":"M","priority":4}`))
	ev, err := translateNtfy(c)
	require.NoError(t, err)
	require.Equal(t, "T", ev.Title)
	require.Equal(t, "M", ev.Vars["message"])
	require.Equal(t, "warning", ev.Severity)
}

func TestDialectRateLimited(t *testing.T) {
	h := newHarness(t, 1, 1) // 1/min：第二次方言推送必拒
	token := createIngest(t, h)
	resp := performJSON(t, h.h, "POST", "/api/v1/ingest-slack/"+token, `{"text":"one"}`)
	require.Equal(t, 202, resp.Code, resp.Body.String())
	resp = performJSON(t, h.h, "POST", "/api/v1/ingest-slack/"+token, `{"text":"two"}`)
	require.Equal(t, 429, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), "rate_limited")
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

func TestRobotDialectsEndToEnd(t *testing.T) {
	h := newHarness(t, 120, 20)
	token := createIngest(t, h)

	cases := []struct {
		path, body string
		wantSource string
		wantTitle  string
	}{
		{"/api/v1/ingest-dingtalk/", `{"msgtype":"text","text":{"content":"磁盘 95%"}}`, "dingtalk", "磁盘 95%"},
		{"/api/v1/ingest-dingtalk/", `{"msgtype":"markdown","markdown":{"title":"发布通知","text":"v1 上线"}}`, "dingtalk", "发布通知"},
		{"/api/v1/ingest-wecom/", `{"msgtype":"markdown","markdown":{"content":"企微告警正文"}}`, "wecom", "企微告警正文"},
		{"/api/v1/ingest-feishu/", `{"msg_type":"text","content":{"text":"飞书消息"}}`, "feishu", "飞书消息"},
		// 未知类型整包透传，不丢内容
		{"/api/v1/ingest-feishu/", `{"msg_type":"interactive","card":{"elements":[]}}`, "feishu", ""},
	}
	for _, tc := range cases {
		resp := performJSON(t, h.h, "POST", tc.path+token, tc.body)
		require.Equal(t, 202, resp.Code, tc.path+" "+resp.Body.String())
	}
}

func TestTranslateRobotExtractsText(t *testing.T) {
	c := app.NewContext(0)
	c.Request.SetBody([]byte(`{"msgtype":"text","text":{"content":"hello from robot"}}`))
	ev, err := translateRobot(c, "dingtalk")
	require.NoError(t, err)
	require.Equal(t, "dingtalk", ev.Source)
	require.Equal(t, "hello from robot", ev.Vars["message"])
	require.Equal(t, "hello from robot", ev.Title)
	require.Equal(t, "text", ev.Labels["msg_type"])

	// 未知类型 → 整包 JSON 作为正文（不丢）
	c2 := app.NewContext(0)
	c2.Request.SetBody([]byte(`{"msgtype":"actionCard","actionCard":{"btns":[]}}`))
	ev2, err := translateRobot(c2, "wecom")
	require.NoError(t, err)
	require.Contains(t, ev2.Vars["message"], "actionCard")

	// 空体 → 400 语义
	_, err = translateRobot(app.NewContext(0), "feishu")
	require.Error(t, err)
}

func TestTranslateNtfyActions(t *testing.T) {
	c := app.NewContext(0)
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.SetBody([]byte(`{"message":"disk 95%","actions":[
		{"type":"http","label":"Ack","url":"https://ops.example/ack","method":"POST","body":"{}"},
		{"type":"view","label":"Detail","url":"https://ops.example/d"},
		{"type":"broadcast","label":"skip","url":"x"}]}`))
	ev, err := translateNtfy(c)
	require.NoError(t, err)
	require.Contains(t, ev.Vars["message"], "🔔 Actions:")
	require.Contains(t, ev.Vars["message"], "POST Ack https://ops.example/ack")
	require.Contains(t, ev.Vars["message"], "GET Detail https://ops.example/d")
	require.NotContains(t, ev.Vars["message"], "broadcast", "未知 action 类型不渲染")
	require.Contains(t, ev.Vars["actions"], `"type":"http"`, "actions JSON 透进 vars 供模板使用")
}

// Slack attachments 老形态（Grafana/遗留工具）：text→blocks→attachments 抽取链
func TestTranslateSlackAttachmentsOnly(t *testing.T) {
	c := app.NewContext(0)
	c.Request.SetBody([]byte(`{"attachments":[
		{"title":"Firing: HighCPU","text":"CPU > 90% on prod-1","fallback":"HighCPU fired"},
		{"fallback":"Resolved"}]}`))
	ev, err := translateSlack(c)
	require.NoError(t, err)
	require.Contains(t, ev.Vars["message"], "Firing: HighCPU")
	require.Contains(t, ev.Vars["message"], "CPU > 90% on prod-1")
	require.Contains(t, ev.Vars["message"], "Resolved", "fallback used when text empty")
}

// 飞书 post 富文本（官方机器人常用形态）
func TestTranslateFeishuPost(t *testing.T) {
	c := app.NewContext(0)
	c.Request.SetBody([]byte(`{"msg_type":"post","content":{"post":{
		"title":"部署通知",
		"content":[[{"tag":"text","text":"服务 api 已发布"},{"tag":"a","text":"查看详情","href":"http://x"}],
		           [{"tag":"text","text":"版本 v1.2.3"}]]}}}`))
	ev, err := translateRobot(c, "feishu")
	require.NoError(t, err)
	require.Equal(t, "部署通知", ev.Title)
	require.Contains(t, ev.Vars["message"], "服务 api 已发布")
	require.Contains(t, ev.Vars["message"], "查看详情")
	require.Contains(t, ev.Vars["message"], "版本 v1.2.3")
	require.Equal(t, "post", ev.Labels["msg_type"])
}
