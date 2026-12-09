package wasm

import (
	"context"
	"fmt"
	"net"
	"net/url"

	"github.com/yi-nology/octopus-v2/pkg/botplugin"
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
		if ip.IP.IsLoopback() {
			if !allowLoopback || !caps.loopback {
				return fmt.Errorf("loopback target denied")
			}
			continue
		}
		if caps.private && ip.IP.IsPrivate() {
			continue
		}
		if !caps.public {
			return fmt.Errorf("public network capability not granted")
		}
		if ip.IP.IsPrivate() || ip.IP.IsLinkLocalUnicast() || ip.IP.IsUnspecified() || ip.IP.IsMulticast() {
			return fmt.Errorf("protected address denied")
		}
	}
	return nil
}

func checkURL(ctx context.Context, raw string, allowLoopback bool, caps networkCaps) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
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
		if ip.IP.IsLoopback() {
			if !allowLoopback || !caps.loopback {
				return fmt.Errorf("loopback target denied")
			}
			continue
		}
		if !caps.public {
			return fmt.Errorf("public network capability not granted")
		}
		if ip.IP.IsPrivate() || ip.IP.IsLinkLocalUnicast() || ip.IP.IsUnspecified() || ip.IP.IsMulticast() {
			return fmt.Errorf("protected address denied")
		}
	}
	return nil
}
