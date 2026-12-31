package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"gzvpn/internal/clientapp"
)

const clientVersion = "1.5.0"

func main() {
	configPath := flag.String("config", "wvtun.json", "客户端 JSON 配置文件")
	pairOnly := flag.Bool("pair", false, "登录 WebVPN，等待路由器审批并保存配置后退出")
	logPath := flag.String("logfile", "", "同时把日志追加写入该文件（便于 GUI 读取配对/交互提示）")
	showVersion := flag.Bool("version", false, "打印版本后退出")
	flag.Parse()
	if *showVersion {
		fmt.Printf("wvtun %s\n", clientVersion)
		return
	}
	var logOut io.Writer = os.Stderr
	var logFile *os.File
	if *logPath != "" {
		f, err := os.OpenFile(*logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			fmt.Fprintf(os.Stderr, "wvtun: 打开日志文件失败: %v\n", err)
			os.Exit(1)
		}
		logFile = f
		defer logFile.Close()
		logOut = io.MultiWriter(os.Stderr, logFile)
	}
	logger := log.New(logOut, "wvtun: ", log.LstdFlags)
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
