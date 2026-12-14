package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"providergateway/internal/config"
	"providergateway/internal/providers"
	"providergateway/internal/server"
)

// version 由发布构建经 -ldflags "-X main.version=vX.Y.Z" 注入，未注入时为 dev。
var version = "dev"

func main() {
	configPath := flag.String("config", "config.json", "配置文件路径（不存在时使用默认渠道 + 环境变量）")
	listen := flag.String("listen", "", "监听地址（覆盖配置与 GATEWAY_LISTEN）")
	showVersion := flag.Bool("version", false, "显示版本并退出")
	flag.Parse()

	if *showVersion {
		fmt.Printf("provider-gateway %s\n", version)
		return
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	if *listen != "" {
		cfg.Listen = *listen
		if err := cfg.Validate(); err != nil {
			log.Fatalf("validate listen override: %v", err)
		}
	}

	reg, runtimes, err := providers.Build(cfg)
	if err != nil {
		log.Fatalf("build providers: %v", err)
	}

	modelCount := len(reg.Models())
	log.Printf("provider-gateway: %d providers, %d models", len(runtimes), modelCount)
	for name := range runtimes {
		log.Printf("  provider %s", name)
	}

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           server.New(cfg, reg, runtimes).Handler(),
		ReadHeaderTimeout: 30 * time.Second,
	}

	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	log.Printf("listening on http://%s (config %s)", cfg.Listen, *configPath)
	if cfg.APIKey == "" {
		log.Printf("warning: gateway api key not set (GATEWAY_API_KEY / config apiKey); anyone who can reach the listen address can use your upstream quotas")
	}
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("serve: %v", err)
	}
}
