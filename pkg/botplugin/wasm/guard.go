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
}

func capsOf(m botplugin.Manifest) networkCaps {
	var c networkCaps
	for _, n := range m.Capabilities.Network {
		switch n {
		case "public":
			c.public = true
		case "loopback":
			c.loopback = true
		}
	}
	return c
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
