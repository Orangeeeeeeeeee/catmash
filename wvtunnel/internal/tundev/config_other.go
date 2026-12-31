//go:build !linux && !windows

package tundev

import "errors"

func Configure(name, cidr string, mtu int) error {
	return errors.New("当前操作系统不支持自动配置 TUN 接口")
}

func ConfigureDNS(name string, servers []string) error {
	if len(servers) == 0 {
		return nil
	}
	return errors.New("当前操作系统不支持自动配置 TUN DNS")
}

func AddRoute(name, cidr, via string) error {
	return errors.New("当前操作系统不支持自动添加路由")
}

func RemoveRoute(name, cidr, via string) error {
	return errors.New("当前操作系统不支持自动删除路由")
}
