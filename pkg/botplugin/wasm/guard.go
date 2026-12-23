package wasm

import (
	"context"
	"fmt"
	"net"
	"net/url"

	"github.com/yi-nology/octopus/pkg/botplugin"
)

type networkCaps struct {
	public   bool
	loopback bool
	private  bool // 仅 SMTP 等显式声明的内置插件使用（内网邮件中继）
}

func capsOf(m botplugin.Manifest) networkCaps {
	var c networkCaps
	for _, n := range m.Capabilities.Network {
		switch n {
		case "public":
			c.public = true
		case "loopback":
			c.loopback = true
		case "private":
			c.private = true
		}
	}
	return c
}

// checkHost 域名/IP 解析层守卫（SMTP 等非 URL 出站用）。
// loopback 需要 loopback 能力 + allowLoopback；private 仅在 private 能力下放行。
func checkHost(ctx context.Context, host string, allowLoopback bool, caps networkCaps) error {
	if host == "" {
		return fmt.Errorf("missing host")
	}
	if allowLoopback && !caps.loopback {
		return fmt.Errorf("loopback capability not granted")
	}
	if !caps.public && !caps.loopback && !caps.private {
		return fmt.Errorf("no network capability")
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return err
	}
	for _, ip := range ips {
		if err := checkHostIP(ip.IP, allowLoopback, caps); err != nil {
			return err
		}
	}
	return nil
}

// checkHostIP 单 IP 规则（非 URL 出站）：loopback 需能力 + allowLoopback；
// private 仅在 private 能力下放行（SMTP 内网中继）。
func checkHostIP(ip net.IP, allowLoopback bool, caps networkCaps) error {
	if ip.IsLoopback() {
		if !allowLoopback || !caps.loopback {
			return fmt.Errorf("loopback target denied")
		}
		return nil
	}
	if caps.private && ip.IsPrivate() {
		return nil
	}
	if !caps.public {
		return fmt.Errorf("public network capability not granted")
	}
	if ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() {
		return fmt.Errorf("protected address denied")
	}
	return nil
}

func checkURL(ctx context.Context, raw string, allowLoopback bool, caps networkCaps) error {
	return checkURLCaps(ctx, raw, allowLoopback, caps, "http", "https")
}

// checkWSURL WebSocket 出站守卫（ws/wss 与 http 同一主机/网段规则）。
func checkWSURL(ctx context.Context, raw string, allowLoopback bool, caps networkCaps) error {
	return checkURLCaps(ctx, raw, allowLoopback, caps, "ws", "wss")
}

func checkURLCaps(ctx context.Context, raw string, allowLoopback bool, caps networkCaps, schemes ...string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	okScheme := false
	for _, s := range schemes {
		if u.Scheme == s {
			okScheme = true
		}
	}
	if !okScheme {
		return fmt.Errorf("unsupported scheme %q", u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("missing host")
	}
	if allowLoopback && !caps.loopback {
		return fmt.Errorf("loopback capability not granted")
	}
	if !caps.public && !caps.loopback {
		return fmt.Errorf("no network capability")
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return err
	}
	for _, ip := range ips {
		if err := checkWSIP(ip.IP, allowLoopback, caps); err != nil {
			return err
		}
	}
	return nil
}

// checkWSIP 是 URL/WS 出站共用的单 IP 规则（loopback 需能力+allowLoopback）。
func checkWSIP(ip net.IP, allowLoopback bool, caps networkCaps) error {
	if ip.IsLoopback() {
		if !allowLoopback || !caps.loopback {
			return fmt.Errorf("loopback target denied")
		}
		return nil
	}
	if !caps.public {
		return fmt.Errorf("public network capability not granted")
	}
	if ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() {
		return fmt.Errorf("protected address denied")
	}
	return nil
}
