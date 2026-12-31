//go:build linux

package tundev

import (
	"context"
	"fmt"
	"net"
	"os/exec"
	"strings"
	"time"

	"github.com/vishvananda/netlink"
)

func linkByName(name string) (netlink.Link, error) {
	link, err := netlink.LinkByName(name)
	if err != nil {
		return nil, fmt.Errorf("查找网络接口 %s 失败: %w", name, err)
	}
	return link, nil
}

// Configure assigns an IPv4 prefix and MTU to a TUN interface and brings it up.
func Configure(name, cidr string, mtu int) error {
	link, err := linkByName(name)
	if err != nil {
		return err
	}
	addr, err := netlink.ParseAddr(cidr)
	if err != nil {
		return fmt.Errorf("解析地址 %q 失败: %w", cidr, err)
	}
	if addr.IP.To4() == nil {
		return fmt.Errorf("仅支持 IPv4 地址: %s", cidr)
	}
	if err := netlink.AddrReplace(link, addr); err != nil {
		return fmt.Errorf("为 %s 配置地址 %s 失败: %w", name, cidr, err)
	}
	if mtu > 0 {
		if err := netlink.LinkSetMTU(link, mtu); err != nil {
			return fmt.Errorf("设置 %s MTU 失败: %w", name, err)
		}
	}
	if err := netlink.LinkSetUp(link); err != nil {
		return fmt.Errorf("启用 %s 失败: %w", name, err)
	}
	return nil
}

func ConfigureDNS(name string, servers []string) error {
	if len(servers) == 0 {
		return nil
	}
	for _, server := range servers {
		ip := net.ParseIP(server)
		if ip == nil || ip.To4() == nil {
			return fmt.Errorf("仅支持 IPv4 DNS: %s", server)
		}
	}
	resolvectl, err := exec.LookPath("resolvectl")
	if err != nil {
		return fmt.Errorf("当前 Linux 客户端需要 resolvectl 才能应用 DNS 策略: %w", err)
	}
	run := func(args ...string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, resolvectl, args...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("resolvectl %s 失败: %w; 输出: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	args := append([]string{"dns", name}, servers...)
	if err := run(args...); err != nil {
		return err
	}
	return run("domain", name, "~.")
}

func AddRoute(name, cidr, via string) error {
	link, err := linkByName(name)
	if err != nil {
		return err
	}
	_, dst, err := net.ParseCIDR(cidr)
	if err != nil {
		return fmt.Errorf("解析路由 %q 失败: %w", cidr, err)
	}
	if dst.IP.To4() == nil {
		return fmt.Errorf("仅支持 IPv4 路由: %s", cidr)
	}
	gw := net.ParseIP(via)
	if gw == nil || gw.To4() == nil {
		return fmt.Errorf("网关地址无效: %s", via)
	}
	route := &netlink.Route{
		LinkIndex: link.Attrs().Index,
		Dst:       dst,
		Gw:        gw.To4(),
	}
	if err := netlink.RouteReplace(route); err != nil {
		return fmt.Errorf("添加路由 %s via %s 失败: %w", cidr, via, err)
	}
	return nil
}

func RemoveRoute(name, cidr, via string) error {
	link, err := linkByName(name)
	if err != nil {
		return err
	}
	_, dst, err := net.ParseCIDR(cidr)
	if err != nil {
		return fmt.Errorf("解析路由 %q 失败: %w", cidr, err)
	}
	gw := net.ParseIP(via)
	if gw == nil || gw.To4() == nil {
		return fmt.Errorf("网关地址无效: %s", via)
	}
	route := &netlink.Route{
		LinkIndex: link.Attrs().Index,
		Dst:       dst,
		Gw:        gw.To4(),
	}
	return netlink.RouteDel(route)
}
