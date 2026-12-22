package http

import (
	"testing"

	"github.com/cloudwego/hertz/pkg/app"
)

// 畸形/任意输入不得 panic：translate* 返回 error 或有效 Event 均可。
// 运行：go test -fuzz=FuzzTranslateDialects -fuzztime=30s ./internal/modules/ingress/transport/http/
func FuzzTranslateDialects(f *testing.F) {
	seeds := [][]byte{
		[]byte(`{"title":"t","message":"m","priority":5,"tags":["fire"],"actions":[{"type":"http","label":"a","url":"u"}]}`),
		[]byte(`{"text":"hi","blocks":[{"type":"section","text":{"type":"mrkdwn","text":"x"}}],"attachments":[{"text":"a","fallback":"f"}]}`),
		[]byte(`{"msgtype":"text","text":{"content":"hi"}}`),
		[]byte(`{"msg_type":"post","content":{"post":{"title":"t","content":[[{"tag":"text","text":"x"}]]}}}`),
		[]byte(`not json at all`),
		[]byte(`{}`),
		[]byte(`[]`),
		[]byte(`null`),
		[]byte(`{"msgtype":"text","text":null}`),
		[]byte(`{"actions":[{"type":"http","url":123}]}`),
		[]byte(`{"text":{"nested":"object"}}`),
		[]byte("\xff\xfe\x00binary"),
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, body []byte) {
		// ntfy JSON 形态
		c := app.NewContext(0)
		c.Request.Header.Set("Content-Type", "application/json")
		c.Request.SetBody(body)
		_, _ = translateNtfy(c)
		// slack 形态
		c2 := app.NewContext(0)
		c2.Request.SetBody(body)
		_, _ = translateSlack(c2)
		// 三机器人方言
		for _, src := range []string{"dingtalk", "wecom", "feishu"} {
			c3 := app.NewContext(0)
			c3.Request.SetBody(body)
			_, _ = translateRobot(c3, src)
		}
	})
}
