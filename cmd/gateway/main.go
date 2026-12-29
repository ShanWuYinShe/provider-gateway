package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"providergateway/internal/checkin"
	"providergateway/internal/config"
	"providergateway/internal/providers"
	"providergateway/internal/server"
	"providergateway/internal/upstream"
)

// version 由发布构建经 -ldflags "-X main.version=vX.Y.Z" 注入，未注入时为 dev。
var version = "dev"

func main() {
	configPath := flag.String("config", "config.json", "配置文件路径（不存在时使用出厂自带渠道 + 环境变量）")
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
	if err := upstream.SetProxy(cfg.Proxy); err != nil {
		log.Fatalf("apply proxy: %v", err)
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

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	dailyCheckin := checkin.New(func() []checkin.Target {
		return checkinTargets(cfg, runtimes)
	}, filepath.Join(providers.StateDir(), "checkin-state.json"))
	go dailyCheckin.Run(ctx)

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	log.Printf("listening on http://%s (config %s)", cfg.Listen, *configPath)
	if cfg.APIKey == "" {
		log.Printf("warning: gateway api key not set (GATEWAY_API_KEY / config apiKey); anyone who can reach the listen address can use your upstream quotas")
	}
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("serve: %v", err)
	}
}

func checkinTargets(cfg *config.Config, runtimes map[string]*providers.Runtime) []checkin.Target {
	targets := make([]checkin.Target, 0, len(runtimes))
	for name, rt := range runtimes {
		if rt == nil || rt.Type != "workbuddy" {
			continue
		}
		pc := cfg.Providers[name]
		runtime := rt
		targets = append(targets, checkin.Target{
			Provider: name,
			Enabled:  pc.DailyCheckinRunnable(),
			At:       pc.DailyCheckinAt(),
			Run:      runtime.Checkin,
		})
	}
	return targets
}
