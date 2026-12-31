//go:build windows

package tundev

import (
	"context"
	"fmt"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func runNetsh(args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "netsh", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("netsh %s 失败: %w; 输出: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func runNetshRetry(args ...string) error {
	var lastErr error
	for i := 0; i < 8; i++ {
		if lastErr = runNetsh(args...); lastErr == nil {
			return nil
		}
		time.Sleep(300 * time.Millisecond)
	}
	return lastErr
}

func Configure(name, cidr string, mtu int) error {
	ip, network, err := net.ParseCIDR(cidr)
	if err != nil {
		return fmt.Errorf("解析地址 %q 失败: %w", cidr, err)
	}
	if ip.To4() == nil {
		return fmt.Errorf("仅支持 IPv4 地址: %s", cidr)
	}
	mask := net.IP(network.Mask).String()
	if err := runNetshRetry(
		"interface", "ipv4", "set", "address",
		"name="+name, "source=static", "address="+ip.To4().String(),
		"mask="+mask, "gateway=none", "store=active",
	); err != nil {
		return err
	}
	if mtu > 0 {
		if err := runNetshRetry(
			"interface", "ipv4", "set", "subinterface",
			name, "mtu="+strconv.Itoa(mtu), "store=active",
		); err != nil {
			return err
		}
	}
	return nil
}

func ConfigureDNS(name string, servers []string) error {
	if len(servers) == 0 {
		// Clear any previously applied static DNS servers when the policy
		// stops pushing DNS.
		_ = runNetsh("interface", "ipv4", "delete", "dnsservers", "name="+name, "all")
		return nil
	}
	for _, server := range servers {
		ip := net.ParseIP(server)
		if ip == nil || ip.To4() == nil {
			return fmt.Errorf("仅支持 IPv4 DNS: %s", server)
		}
	}
	if err := runNetshRetry(
		"interface", "ipv4", "set", "dnsservers",
		"name="+name, "source=static", "address="+servers[0],
		"register=primary", "validate=no",
	); err != nil {
		return err
	}
	for i, server := range servers[1:] {
		if err := runNetshRetry(
			"interface", "ipv4", "add", "dnsservers",
			"name="+name, "address="+server,
			"index="+strconv.Itoa(i+2), "validate=no",
		); err != nil {
			return err
		}
	}
	return nil
}

func AddRoute(name, cidr, via string) error {
	// Remove an existing route so repeated runs stay idempotent.
	_ = runNetsh("interface", "ipv4", "delete", "route",
		"prefix="+cidr, "interface="+name, "nexthop="+via)
	return runNetshRetry("interface", "ipv4", "add", "route",
		"prefix="+cidr, "interface="+name, "nexthop="+via,
		"metric=5", "store=active")
}

func RemoveRoute(name, cidr, via string) error {
	return runNetsh("interface", "ipv4", "delete", "route",
		"prefix="+cidr, "interface="+name, "nexthop="+via)
}
