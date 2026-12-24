package wasm

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// 句柄是顺序递增的 int32：必须按 guest module 归属隔离，否则其他插件可枚举读取/关闭。
func TestHandleOwnershipIsolation(t *testing.T) {
	h := &Host{ws: map[int32]*wsConn{}}
	handle := h.storeResponse("bot-a", []byte("secret"))

	_, ok := h.loadResponseFor("bot-b", handle)
	require.False(t, ok, "foreign module must not read response handle")
	data, ok := h.loadResponseFor("bot-a", handle)
	require.True(t, ok)
	require.Equal(t, "secret", string(data))

	h.deleteResponseFor("bot-b", handle)
	_, ok = h.loadResponseFor("bot-a", handle)
	require.True(t, ok, "foreign module must not delete response handle")
	h.deleteResponseFor("bot-a", handle)
	_, ok = h.loadResponseFor("bot-a", handle)
	require.False(t, ok)

	h.ws[1] = &wsConn{owner: "bot-a/receive-ch-1"}
	require.Nil(t, h.wsGet("bot-b/0", 1), "other plugin must not access ws handle")
	require.NotNil(t, h.wsGet("bot-a/0", 1), "instances of same plugin share ws handle via state KV")
	h.wsDrop("bot-b/0", 1)
	require.NotNil(t, h.ws[1], "foreign plugin must not drop another plugin's ws handle")
}

func TestDropResponsesByOwner(t *testing.T) {
	h := &Host{}
	h.storeResponse("a", []byte("1"))
	h.storeResponse("b", []byte("2"))
	h.dropResponsesByOwner("a")
	count := 0
	h.responses.Range(func(_, _ any) bool { count++; return true })
	require.Equal(t, 1, count)
}

// 连接层守卫：URL 校验被绕过（如 DNS 首查公网、拨号重绑回环）时，拨号层仍必须拒绝。
func TestHTTPHostDialGuardRejectsLoopback(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(200)
	}))
	defer srv.Close()

	h := &Host{opts: Options{HTTPTimeout: 2 * time.Second, MaxResponseBytes: 1 << 20}}
	_, code := h.doHTTP(context.Background(), wireHTTPRequest{Method: "GET", URL: srv.URL}, networkCaps{public: true})
	require.NotEqual(t, int32(0), code, "dial guard must reject loopback resolution")
	require.Zero(t, hits, "request must not reach loopback server")
}

func TestSMTPDialGuardAndHeaderSanitize(t *testing.T) {
	dial := smtpDialContext(networkCaps{public: true})
	_, err := dial(context.Background(), "tcp", "127.0.0.1:25")
	require.Error(t, err)
	require.Contains(t, err.Error(), "loopback")

	require.NoError(t, checkHostIP(net.ParseIP("10.0.0.5"), false, networkCaps{private: true}))
	require.Error(t, checkHostIP(net.ParseIP("10.0.0.5"), false, networkCaps{public: true}))

	msg := buildMIMEMessage(
		"from@example.com\r\nBcc: evil@example.com",
		[]string{"to@example.com\r\nX-Injected: 1"},
		"subj\r\nBcc: evil2",
		"body", false,
	)
	require.NotContains(t, msg, "\r\nBcc:")
	require.NotContains(t, msg, "\r\nX-Injected:")
	require.Contains(t, msg, "\r\n\r\nbody")

	require.Error(t, validateSMTPRequest(wireSMTPRequest{Host: "smtp.example.com:25", From: "a@b", To: []string{"c@d"}}))
	require.Error(t, validateSMTPRequest(wireSMTPRequest{Host: "smtp.example.com", Port: 70000, From: "a@b", To: []string{"c@d"}}))
	require.Error(t, validateSMTPRequest(wireSMTPRequest{Host: "smtp.example.com", From: "a@b", To: nil}))
	require.NoError(t, validateSMTPRequest(wireSMTPRequest{Host: "smtp.example.com", Port: 587, From: "a@b", To: []string{"c@d"}}))
}
