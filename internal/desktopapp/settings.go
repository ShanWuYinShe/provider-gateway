package desktopapp

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"providergateway/internal/config"
	"providergateway/internal/server"
	"providergateway/internal/upstream"
)

func (a *App) SetListen(addr string) error {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return fmt.Errorf("listen address is empty")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if addr == a.cfg.Listen {
		if err := a.saveLocked(); err != nil {
			return err
		}
		a.maybeSyncHarnessesLocked()
		return nil
	}
	probe := *a.cfg
	probe.Listen = addr
	if err := probe.Validate(); err != nil {
		return err
	}
	if !a.running {
		a.cfg.Listen = addr
		if err := a.saveLocked(); err != nil {
			return err
		}
		a.maybeSyncHarnessesLocked()
		return nil
	}
	// 运行中改地址：先在新地址上绑好监听，失败则保持旧服务不动；成功后切换并停掉旧服务。
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, err)
	}
	oldAddr := a.cfg.Listen
	oldSrv := a.httpServer
	a.cfg.Listen = addr
	if err := a.saveLocked(); err != nil {
		_ = listener.Close()
		a.cfg.Listen = oldAddr
		return err
	}
	srv := &http.Server{Addr: addr, Handler: server.NewWithMonitor(a.cfg, a.reg, a.runtimes, a.monitor).Handler(), ReadHeaderTimeout: 30 * time.Second}
	a.httpServer = srv
	a.serveErr = nil
	if oldSrv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = oldSrv.Shutdown(ctx)
		cancel()
	}
	a.serveAsync(srv, listener)
	a.maybeSyncHarnessesLocked()
	return nil
}

func (a *App) SetGatewayAPIKey(key string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cfg.APIKey = strings.TrimSpace(key)
	if err := a.saveLocked(); err != nil {
		return err
	}
	a.maybeSyncHarnessesLocked()
	return nil
}

// SetProxy 保存并全局应用上游代理（留空=跟随系统环境变量代理）。
// 先校验并热更新客户端，再写配置文件，避免保存失败导致运行态与配置不一致。
func (a *App) SetProxy(raw string) error {
	clean, _, err := config.ValidateProxyURL(raw)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := upstream.SetProxy(clean); err != nil {
		return err
	}
	old := a.cfg.Proxy
	a.cfg.Proxy = clean
	if err := a.saveLocked(); err != nil {
		a.cfg.Proxy = old
		_ = upstream.SetProxy(old)
		return err
	}
	return nil
}

// GetGatewayAPIKey 返回当前网关密钥，仅用于桌面端“显示/隐藏”切换，
// 不随 GetState 周期轮询下发。
func (a *App) GetGatewayAPIKey() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg.APIKey
}

// SetProviderAPIKey 保存某渠道的上游 API 密钥到配置（明文落盘 0600；留空=清除）。
// 密钥不经 GetState 回显，仅暴露是否已配置及环境变量来源。
func (a *App) SetProviderAPIKey(name string, key string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	pc, ok := a.cfg.Providers[name]
	if !ok {
		return fmt.Errorf("unknown provider %q", name)
	}
	pc.APIKey = strings.TrimSpace(key)
	a.cfg.Providers[name] = pc
	if err := a.saveLocked(); err != nil {
		return err
	}
	a.syncProviderLocked(name)
	return nil
}

// GetProviderAPIKey 返回某渠道当前生效的上游 API 密钥，仅用于桌面端
// “显示/隐藏密码”切换，不随 GetState 周期轮询下发。
func (a *App) GetProviderAPIKey(name string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	rt, ok := a.runtimes[name]
	if !ok {
		return "", fmt.Errorf("unknown provider %q", name)
	}
	return rt.APIKeyValue(), nil
}

func (a *App) SetProviderEnabled(name string, enabled bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	pc, ok := a.cfg.Providers[name]
	if !ok {
		return fmt.Errorf("unknown provider %q", name)
	}
	b := enabled
	pc.Enabled = &b
	a.cfg.Providers[name] = pc
	if err := a.saveLocked(); err != nil {
		return err
	}
	a.syncProviderLocked(name)
	a.syncCodexCatalogLocked()
	a.maybeSyncHarnessesLocked()
	return nil
}
