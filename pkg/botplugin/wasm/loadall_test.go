package wasm

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestLoadAllProductionBots 全量加载 plugins/bots/*.wasm（脚本产物必须存在），
// 验证 21 个插件均可实例化且 manifest name 唯一。
func TestLoadAllProductionBots(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "plugins", "bots")
	entries, err := filepath.Glob(filepath.Join(dir, "*.wasm"))
	if err != nil || len(entries) < 21 {
		t.Skipf("production bots not built (run script/build_bots.sh): %d found", len(entries))
	}
	h, err := New(context.Background(), dir, Options{
		MaxInstances: 1, CallTimeout: 30 * time.Second,
	})
	require.NoError(t, err)
	defer h.Close(context.Background())

	manifests := h.Manifests()
	require.Len(t, manifests, 21)
	names := map[string]bool{}
	for _, m := range manifests {
		require.NoError(t, m.Validate(), m.Name)
		require.False(t, names[m.Name], "duplicate "+m.Name)
		names[m.Name] = true
	}
	for _, want := range []string{"webhook", "feishu_bot", "telegram", "onebot", "slack", "discord",
		"dingtalk_bot", "kook", "qq_official", "line", "matrix", "mattermost", "satori", "wechat_mp", "wechat_app", "dingtalk_work", "feishu_app", "email", "weixin_claw", "wecom_bot", "lanxin"} {
		require.True(t, names[want], "missing "+want)
	}
	require.NoError(t, os.Unsetenv("GOOS"))
}
