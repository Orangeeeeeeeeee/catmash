package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"gzvpn/internal/clientapp"
)

func main() {
	configPath := flag.String("config", "wvtun.json", "客户端 JSON 配置文件")
	pairOnly := flag.Bool("pair", false, "登录 WebVPN，等待路由器审批并保存配置后退出")
	flag.Parse()
	logger := log.New(os.Stderr, "wvtun: ", log.LstdFlags)
	cfg, err := clientapp.LoadConfigForPairing(*configPath)
	if err != nil {
		logger.Fatalf("读取配置失败: %v", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *pairOnly || strings.TrimSpace(cfg.Token) == "" {
		cfg, err = clientapp.PairInteractive(ctx, cfg, os.Stdin, os.Stdout, logger)
		if err != nil {
			logger.Fatalf("配对失败: %v", err)
		}
		if err := clientapp.SaveConfig(*configPath, cfg); err != nil {
			logger.Fatalf("保存配置失败: %v", err)
		}
		logger.Printf("配对完成，配置已保存: %s", *configPath)
		if *pairOnly {
			return
		}
	}
	if err := cfg.Normalize(); err != nil {
		logger.Fatalf("配置无效: %v", err)
	}
	if err := clientapp.Run(ctx, cfg, os.Stdin, os.Stdout, logger); err != nil {
		logger.Fatalf("%v", err)
	}
}
