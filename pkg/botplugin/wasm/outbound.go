package wasm

import (
	"net/http"
	"time"
)

// OutboundClient 带 SSRF 拨号守卫的 HTTP client（回调类出站，如 delivery webhook）。
//
// 与 bot 出站同一套规则：公网恒放行；回环/内网地址需要调用方显式
// allowLoopback（集成方回调常部署在内网，与 webhook bot 的 opt-in 同语义）；
// 连接层逐 IP 校验（复用 wsNetDial）防 DNS rebinding。
func OutboundClient(allowLoopback bool, timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy:       nil,
			DialContext: wsNetDial(allowLoopback, networkCaps{public: true, loopback: true}),
		},
	}
}
