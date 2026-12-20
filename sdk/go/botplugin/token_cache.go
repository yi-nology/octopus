package botplugin

import (
	"sync"
	"time"
)

// TokenCache access_token 实例内缓存（提前 300s 失效）。
// OAuth 型 bot（dingtalk_work/wechat_app/wechat_mp/feishu_app）共用实现；
// 各 bot 是独立 main 包（独立 wasm 实例），这里只共享类型，不共享状态。
type TokenCache struct {
	mu      sync.Mutex
	token   string
	expires time.Time
}

// Get 返回未过期的缓存 token，过期返回空串。
func (c *TokenCache) Get() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Now().Before(c.expires) {
		return c.token
	}
	return ""
}

// Set 写入 token 与 TTL（内部提前 300s 视为过期，避免临界期用失效 token）。
func (c *TokenCache) Set(token string, ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.token = token
	c.expires = time.Now().Add(ttl - 300*time.Second)
}
