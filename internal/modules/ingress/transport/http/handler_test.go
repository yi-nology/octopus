package http

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/stretchr/testify/require"

	"github.com/yi-nology/octopus/internal/kernel/clock"
	"github.com/yi-nology/octopus/internal/kernel/id"
	"github.com/yi-nology/octopus/internal/modules/ingress/adapter/mysql"
	"github.com/yi-nology/octopus/internal/modules/ingress/adapter/source"
	ingressapp "github.com/yi-nology/octopus/internal/modules/ingress/app"
	"github.com/yi-nology/octopus/internal/platform/auth"
	"github.com/yi-nology/octopus/internal/platform/config"
	"github.com/yi-nology/octopus/internal/platform/database"
	"github.com/yi-nology/octopus/internal/platform/httpserver"
	"github.com/yi-nology/octopus/internal/platform/keyedlimiter"
	"github.com/yi-nology/octopus/internal/testkit"
)

type testRenderer struct{}

func (testRenderer) RenderByID(context.Context, string, string, map[string]any) (string, error) {
	return "rendered-by-template", nil
}
func (testRenderer) RenderText(_ context.Context, content string, _ map[string]any) (string, error) {
	return "rendered-default", nil
}

type testDeliverer struct{ sent int }

func (d *testDeliverer) QuickEnqueue(context.Context, string, string, string) error {
	d.sent++
	return nil
}

type testChecker struct{}

func (testChecker) ValidateChannel(context.Context, string, string) error  { return nil }
func (testChecker) ValidateTemplate(context.Context, string, string) error { return nil }

type harness struct {
	h *server.Hertz
}

type fakeAck struct{}

func (fakeAck) LookupAck(_ context.Context, ownerID, sessionID string,
) (bool, bool, string, string, string, *time.Time, error) {
	switch sessionID {
	case "missing":
		return false, false, "", "", "", nil, nil
	case "acked":
		at := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
		return true, true, "approve", "alice", "", &at, nil
	default:
		return true, false, "", "", "", nil, nil
	}
}

func newHarness(t *testing.T, perMin, burst int) *harness {
	t.Helper()
	db := testkit.NewSQLite(t)
	require.NoError(t, database.Migrate(db, mysql.Migrations()))
	a := ingressapp.New(
		mysql.NewIngestRepository(db), mysql.NewTicketRepository(db),
		source.NewRegistry(source.Prometheus{}, source.Zeus{}, source.Agent{}, source.Generic{}),
		testRenderer{}, &testDeliverer{}, testChecker{}, id.NewULID(), clock.System{},
	)
	h := httpserver.New(config.ServerConfig{Addr: ":0"})
	h.Use(auth.Middleware(config.AuthConfig{DevUserID: "u1", AdminRoleIDs: []string{"1"}}))
	limiter := keyedlimiter.New[string](burst, perMin, keyedlimiter.WithMaxEntries(10000, 60))
	New(a).WithRateLimiter(limiter).WithAgentAck(fakeAck{}).Register(h)
	return &harness{h: h}
}

func performJSON(t *testing.T, h *server.Hertz, method, path, body string, headers ...ut.Header) *ut.ResponseRecorder {
	t.Helper()
	var b *ut.Body
	if body != "" {
		b = &ut.Body{Body: bytes.NewBufferString(body), Len: len(body)}
	}
	return ut.PerformRequest(h.Engine, method, path, b, append([]ut.Header{
		{Key: "Content-Type", Value: "application/json"},
	}, headers...)...)
}

const testRuleJSON = `{
	"name":"crit","match":{"severity":["critical"]},
	"dedup":{"group_by":["alertname","instance"],"window_seconds":300},
	"actions":[{"channels":["01JC1"]}],
	"escalate":{"after_minutes":30,"channels":["01JESC"],"max_repeats":2}
}`

func TestIngestCRUDAndRotate(t *testing.T) {
	h := newHarness(t, 120, 20)
	resp := performJSON(t, h.h, "POST", "/api/v1/ingests",
		`{"name":"am-prod","source":"prometheus","config":{"targets":["01JC1"],"rules":[`+testRuleJSON+`]}}`)
	require.Equal(t, 201, resp.Code, resp.Body.String())
	var created struct {
		Data struct {
			Ingest struct {
				ID       string `json:"id"`
				Endpoint string `json:"endpoint"`
			} `json:"ingest"`
			Token string `json:"token"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &created))
	require.NotEmpty(t, created.Data.Ingest.ID)
	require.NotEmpty(t, created.Data.Token)
	require.Contains(t, created.Data.Ingest.Endpoint, "/api/v1/ingest/")

	// 详情回显接入地址（含完整 token，产品语义与 v1 一致）
	resp = ut.PerformRequest(h.h.Engine, "GET", "/api/v1/ingests/"+created.Data.Ingest.ID, nil)
	require.Contains(t, resp.Body.String(), created.Data.Token)

	// 非法 expr → 400
	resp = performJSON(t, h.h, "PATCH", "/api/v1/ingests/"+created.Data.Ingest.ID,
		`{"name":"am-prod","config":{"rules":[{"match":{"expr":"env =="},"actions":[{"channels":["01JC1"]}]}]}}`)
	require.Equal(t, 400, resp.Code, resp.Body.String())

	// rotate
	resp = performJSON(t, h.h, "POST", "/api/v1/ingests/"+created.Data.Ingest.ID+"/rotate-token", "")
	require.Equal(t, 200, resp.Code)
	var rotated struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &rotated))
	require.NotEqual(t, created.Data.Token, rotated.Data.Token)

	// 旧 token 失效 → 404
	resp = performJSON(t, h.h, "POST", "/api/v1/ingest/"+created.Data.Token,
		`{"status":"firing","alerts":[]}`, ut.Header{Key: "X-Auth-User-Id", Value: ""})
	require.Equal(t, 404, resp.Code, resp.Body.String())
}

func TestIngestEndpointPipelineAndRateLimit(t *testing.T) {
	h := newHarness(t, 120, 20)
	resp := performJSON(t, h.h, "POST", "/api/v1/ingests",
		`{"name":"am","source":"prometheus","config":{"targets":["01JC1"],"rules":[`+testRuleJSON+`]}}`)
	var created struct {
		Data struct {
			Ingest struct {
				ID string `json:"id"`
			} `json:"ingest"`
			Token string `json:"token"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &created))

	payload := `{"version":"4","status":"firing","alerts":[{"status":"firing",
		"labels":{"alertname":"HighCPU","instance":"i1","severity":"critical"},
		"annotations":{"summary":"cpu"},"fingerprint":"fp-9"}]}`

	resp = performJSON(t, h.h, "POST", "/api/v1/ingest/"+created.Data.Token, payload)
	require.Equal(t, 202, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), `"accepted":true`)

	// 同窗口第二次 → suppressed
	resp = performJSON(t, h.h, "POST", "/api/v1/ingest/"+created.Data.Token, payload)
	require.Equal(t, 202, resp.Code)
	require.Contains(t, resp.Body.String(), `"suppressed":true`)

	// resolved → 关单 + 恢复通知
	resolved := `{"version":"4","status":"resolved","alerts":[{"status":"resolved",
		"labels":{"alertname":"HighCPU","instance":"i1","severity":"critical"}}]}`
	resp = performJSON(t, h.h, "POST", "/api/v1/ingest/"+created.Data.Token, resolved)
	require.Equal(t, 202, resp.Code)
	require.Contains(t, resp.Body.String(), `"accepted":true`)

	// 工单列表
	resp = ut.PerformRequest(h.h.Engine, "GET", "/api/v1/tickets?status=resolved", nil)
	require.Equal(t, 200, resp.Code)
	require.Contains(t, resp.Body.String(), `"total":1`)

	// 手动关单 404（已 resolved）
	var tickets struct {
		Data struct {
			Items []struct {
				ID string `json:"id"`
			} `json:"items"`
		} `json:"data"`
	}
	_ = json.Unmarshal(resp.Body.Bytes(), &tickets)
	resp = performJSON(t, h.h, "POST", "/api/v1/tickets/"+tickets.Data.Items[0].ID+"/resolve", "")
	require.Equal(t, 404, resp.Code) // 已 resolved 的工单再关单 → not found
}

func TestIngestRateLimited(t *testing.T) {
	h := newHarness(t, 1, 1) // 1/min，第二次必拒
	resp := performJSON(t, h.h, "POST", "/api/v1/ingests",
		`{"name":"am","source":"prometheus","config":{"targets":["01JC1"]}}`)
	var created struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &created))

	payload := `{"status":"firing","alerts":[{"status":"firing","labels":{"alertname":"A"}}]}`
	resp = performJSON(t, h.h, "POST", "/api/v1/ingest/"+created.Data.Token, payload)
	require.Equal(t, 202, resp.Code)
	resp = performJSON(t, h.h, "POST", "/api/v1/ingest/"+created.Data.Token, payload)
	require.Equal(t, 429, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), "rate_limited")
}

func TestTemplateOverrideOnIngest(t *testing.T) {
	h := newHarness(t, 120, 20)
	resp := performJSON(t, h.h, "POST", "/api/v1/ingests",
		`{"name":"am","source":"prometheus","config":{"targets":["01JC1"]}}`)
	var created struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &created))
	payload := `{"status":"firing","alerts":[{"status":"firing","labels":{"alertname":"A","severity":"critical"}}]}`
	resp = performJSON(t, h.h, "POST", "/api/v1/ingest/"+created.Data.Token+"?template_id=01JTPL", payload)
	require.Equal(t, 202, resp.Code, resp.Body.String())
}

func TestIngestUnknownToken(t *testing.T) {
	h := newHarness(t, 120, 20)
	resp := performJSON(t, h.h, "POST", "/api/v1/ingest/unknown-token", `{}`)
	require.Equal(t, 404, resp.Code)
}

func TestAgentAckEndpoint(t *testing.T) {
	h := newHarness(t, 120, 20)
	resp := performJSON(t, h.h, "POST", "/api/v1/ingests",
		`{"name":"am","source":"agent","config":{}}`)
	var created struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &created))

	// 404：会话不存在
	resp = ut.PerformRequest(h.h.Engine, "GET",
		"/api/v1/ingest/"+created.Data.Token+"/agent/ack?session_id=missing", nil)
	require.Equal(t, 404, resp.Code, resp.Body.String())

	// 未确认：ack null
	resp = ut.PerformRequest(h.h.Engine, "GET",
		"/api/v1/ingest/"+created.Data.Token+"/agent/ack?session_id=pending", nil)
	require.Equal(t, 200, resp.Code)
	require.Contains(t, resp.Body.String(), `"ack":null`)

	// 已确认
	resp = ut.PerformRequest(h.h.Engine, "GET",
		"/api/v1/ingest/"+created.Data.Token+"/agent/ack?session_id=acked", nil)
	require.Equal(t, 200, resp.Code)
	require.Contains(t, resp.Body.String(), `"action":"approve"`)
	require.Contains(t, resp.Body.String(), `"by":"alice"`)

	// 缺 session_id → 400
	resp = ut.PerformRequest(h.h.Engine, "GET",
		"/api/v1/ingest/"+created.Data.Token+"/agent/ack", nil)
	require.Equal(t, 400, resp.Code)
}

func TestAgentAckTokenValidity(t *testing.T) {
	h := newHarness(t, 120, 20)
	type created struct {
		Data struct {
			Ingest struct {
				ID string `json:"id"`
			} `json:"ingest"`
			Token string `json:"token"`
		} `json:"data"`
	}

	// 非 agent 来源的接入 token 不能读取 agent ack
	resp := performJSON(t, h.h, "POST", "/api/v1/ingests",
		`{"name":"am","source":"prometheus","config":{}}`)
	require.Equal(t, 201, resp.Code, resp.Body.String())
	var prom created
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &prom))
	resp = performJSON(t, h.h, "GET",
		"/api/v1/ingest/"+prom.Data.Token+"/agent/ack?session_id=pending", "")
	require.Equal(t, 404, resp.Code, resp.Body.String())

	// agent 接入端点归档后 token 同样失效
	resp = performJSON(t, h.h, "POST", "/api/v1/ingests",
		`{"name":"agent","source":"agent","config":{}}`)
	require.Equal(t, 201, resp.Code, resp.Body.String())
	var ag created
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &ag))
	resp = performJSON(t, h.h, "DELETE", "/api/v1/ingests/"+ag.Data.Ingest.ID, "")
	require.Equal(t, 200, resp.Code, resp.Body.String())
	resp = performJSON(t, h.h, "GET",
		"/api/v1/ingest/"+ag.Data.Token+"/agent/ack?session_id=pending", "")
	require.Equal(t, 404, resp.Code, resp.Body.String())
}
