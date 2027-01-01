package desktopapp

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"

	"providergateway/internal/server"
)

func (a *App) startGatewayLocked() error {
	if a.running {
		return fmt.Errorf("gateway already running on %s", a.cfg.Listen)
	}
	srv := &http.Server{Addr: a.cfg.Listen, Handler: server.NewWithMonitor(a.cfg, a.reg, a.runtimes, a.monitor).Handler(), ReadHeaderTimeout: 30 * time.Second}
	a.httpServer = srv
	a.running = true
	a.serveErr = nil
	a.serveAsync(srv, nil)
	return nil
}

func (a *App) StartGateway() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.startGatewayLocked()
}

// shutdownGatewayLocked 与 StopGateway 等价，但要求调用方已持有 a.mu。
// 自定义端点 CRUD 在改 runtimes map 前先 Shutdown，避免运行中的 handler 读 map 竞争。
func (a *App) shutdownGatewayLocked() error {
	srv := a.httpServer
	if srv == nil {
		a.running = false
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := srv.Shutdown(ctx)
	a.httpServer = nil
	a.running = false
	if err != nil {
		return fmt.Errorf("shutdown gateway: %w", err)
	}
	return nil
}

// serveAsync 在后台跑 HTTP 服务；仅当退出的是当前服务时才回写运行状态，
// 避免改地址重绑后旧服务 goroutine 把新服务的状态冲掉。
func (a *App) serveAsync(srv *http.Server, listener net.Listener) {
	go func() {
		var err error
		if listener != nil {
			err = srv.Serve(listener)
		} else {
			err = srv.ListenAndServe()
		}
		a.mu.Lock()
		if a.httpServer == srv {
			a.running = false
			if err != nil && err != http.ErrServerClosed {
				a.serveErr = err
			}
		}
		a.mu.Unlock()
	}()
}

func (a *App) StopGateway() error {
	a.mu.Lock()
	srv := a.httpServer
	a.mu.Unlock()
	if srv == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := srv.Shutdown(ctx)
	a.mu.Lock()
	a.httpServer = nil
	a.running = false
	a.mu.Unlock()
	return err
}

func (a *App) IsRunning() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.running
}
