package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"gzvpn/internal/tundev"
	"gzvpn/internal/tunnel"
)

const gatewayVersion = "1.5.0"

func main() {
	configPath := flag.String("config", "/etc/wvtun/gateway.json", "网关 JSON 配置文件")
	showVersion := flag.Bool("version", false, "打印版本后退出")
	flag.Parse()
	if *showVersion {
		fmt.Printf("wvtun-gateway %s\n", gatewayVersion)
		return
	}
	logger := log.New(os.Stderr, "wvtun-gateway: ", log.LstdFlags)

	cfg, err := tunnel.LoadServerConfig(*configPath)
	if err != nil {
		logger.Fatalf("读取配置失败: %v", err)
	}
	cfg, err = cfg.Normalized()
	if err != nil {
		logger.Fatalf("配置无效: %v", err)
	}
	dev, err := tundev.Open(cfg.TUN, cfg.MTU)
	if err != nil {
		logger.Fatalf("%v", err)
	}
	actualName := dev.Name()
	if err := tundev.Configure(actualName, cfg.TUNAddr, cfg.MTU); err != nil {
		_ = dev.Close()
		logger.Fatalf("配置 TUN 失败: %v", err)
	}
	server, err := tunnel.NewServer(cfg, dev, logger)
	if err != nil {
		_ = dev.Close()
		logger.Fatalf("创建网关失败: %v", err)
	}
	server.SetConfigPath(*configPath)
	logger.Printf("TUN %s 就绪，地址 %s，MTU %d", actualName, cfg.TUNAddr, cfg.MTU)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := server.Run(ctx); err != nil {
		logger.Fatalf("网关退出: %v", err)
	}
	logger.Printf("网关已停止")
}
