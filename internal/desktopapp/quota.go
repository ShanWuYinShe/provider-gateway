package desktopapp

import (
	"context"
	"fmt"
	"sort"
	"time"

	"providergateway/internal/config"
	"providergateway/internal/providers"
)

const quotaQueryTimeout = 20 * time.Second
const quotaAutoRefreshInterval = 5 * time.Minute

func runPeriodic(ctx context.Context, interval time.Duration, fn func()) {
	if ctx == nil || interval <= 0 {
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			fn()
		}
	}
}

// RunQuotaAutoRefresh 在桌面应用存活期间定时刷新额度缓存；首次刷新已由 New 启动。
func (a *App) RunQuotaAutoRefresh(ctx context.Context) {
	runPeriodic(ctx, quotaAutoRefreshInterval, func() {
		_, _ = a.RefreshQuotas()
	})
}

// QuotaView 在 desktopapp.go 中定义，这里负责查询与归一化。
func quotaViewFromResult(r providers.QuotaResult) QuotaView {
	// 未设置密钥时统一展示「未设置密钥」，避免把无 key 误报成认证失败。
	if r.Status == providers.QuotaStatusNoKey {
		r.Error = "未设置密钥"
	}
	v := QuotaView{
		Status:    r.Status,
		Kind:      r.Kind,
		Summary:   r.Summary,
		Error:     r.Error,
		CheckedAt: r.CheckedAt,
		Metrics:   r.Metrics,
	}
	if d, ok := r.Details.(*providers.CustomQuotaDetails); ok && d.Quota != nil {
		v.Values = d.Quota.Values
	}
	return v
}

// refreshQuotasLocked 并发查询所有已配置渠道的额度；调用方需持有 a.mu。
// 使用独立缓存与 goroutine，避免阻塞 GetState 与 Wails 事件循环。
func (a *App) refreshQuotasLocked() {
	if a.quotaInflight {
		return
	}
	// 首帧先给所有渠道一个 loading 占位，避免前端闪烁「不支持」。
	if a.quotas == nil {
		a.quotas = map[string]QuotaView{}
	}
	for name := range a.runtimes {
		if _, ok := a.quotas[name]; !ok {
			a.quotas[name] = QuotaView{Status: "loading"}
		}
	}
	a.quotaInflight = true
	done := make(chan struct{})
	a.quotaDone = done
	names := make([]string, 0, len(a.runtimes))
	for name := range a.runtimes {
		names = append(names, name)
	}
	sort.Strings(names)
	runtimes := make([]*providers.Runtime, 0, len(names))
	for _, name := range names {
		runtimes = append(runtimes, a.runtimes[name])
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), quotaQueryTimeout)
		defer cancel()
		results := make(chan struct {
			name string
			view QuotaView
		}, len(runtimes))
		for _, rt := range runtimes {
			go func(rt *providers.Runtime) {
				results <- struct {
					name string
					view QuotaView
				}{rt.Name, quotaViewFromResult(rt.QueryQuota(ctx))}
			}(rt)
		}
		views := make(map[string]QuotaView, len(runtimes))
		for range runtimes {
			item := <-results
			views[item.name] = item.view
		}
		a.mu.Lock()
		a.quotas = views
		a.quotaUpdatedAt = time.Now().UTC().Format(time.RFC3339)
		a.quotaInflight = false
		close(done)
		a.mu.Unlock()
	}()
}

// RefreshQuotas 立即刷新所有渠道额度，返回最新视图（供桌面端按钮调用）。
func (a *App) RefreshQuotas() (map[string]QuotaView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), quotaQueryTimeout)
	defer cancel()
	a.mu.Lock()
	if a.quotaInflight {
		// 已有后台刷新在跑；等待它完成后再返回最新结果，避免拿到过期的 loading 占位。
		inflight := a.quotaDone
		a.mu.Unlock()
		<-inflight
		a.mu.Lock()
		out := make(map[string]QuotaView, len(a.quotas))
		for k, v := range a.quotas {
			out[k] = v
		}
		a.mu.Unlock()
		return out, nil
	}
	a.quotaInflight = true
	runtimes := make(map[string]*providers.Runtime, len(a.runtimes))
	for k, v := range a.runtimes {
		runtimes[k] = v
	}
	done := make(chan struct{})
	a.quotaDone = done
	a.mu.Unlock()
	views := make(map[string]QuotaView, len(runtimes))
	for name, rt := range runtimes {
		views[name] = quotaViewFromResult(rt.QueryQuota(ctx))
	}
	a.mu.Lock()
	a.quotas = views
	a.quotaUpdatedAt = time.Now().UTC().Format(time.RFC3339)
	a.quotaInflight = false
	close(done)
	a.mu.Unlock()
	return views, nil
}

// RefreshProviderQuota 只刷新单个 provider 的额度，不影响其它渠道缓存。
func (a *App) RefreshProviderQuota(name string) (QuotaView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), quotaQueryTimeout)
	defer cancel()
	a.mu.Lock()
	rt, ok := a.runtimes[name]
	if !ok {
		a.mu.Unlock()
		return QuotaView{}, fmt.Errorf("unknown provider %q", name)
	}
	inflight := a.quotaDone
	a.mu.Unlock()
	// 等待整体刷新结束，避免单渠道结果被随后完成的全量刷新覆盖。
	if inflight != nil {
		<-inflight
	}
	view := quotaViewFromResult(rt.QueryQuota(ctx))
	a.mu.Lock()
	if a.quotas == nil {
		a.quotas = map[string]QuotaView{}
	}
	a.quotas[name] = view
	a.quotaUpdatedAt = time.Now().UTC().Format(time.RFC3339)
	a.mu.Unlock()
	return view, nil
}

// AddBuiltinProvider 从内置预设一键添加渠道（自动包含协议、目录与额度配置）。
func (a *App) AddBuiltinProvider(name string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, exists := a.cfg.Providers[name]; exists {
		return nil
	}
	pc, err := config.PresetProviderConfig(name)
	if err != nil {
		return err
	}
	probe := *a.cfg
	probe.Providers = make(map[string]config.ProviderConfig, len(a.cfg.Providers)+1)
	for k, v := range a.cfg.Providers {
		probe.Providers[k] = v
	}
	probe.Providers[name] = pc
	if err := probe.Validate(); err != nil {
		return err
	}
	_, exists := a.cfg.Providers[name]
	oldPC := a.cfg.Providers[name]
	wasRunning := a.running
	if wasRunning {
		if err := a.shutdownGatewayLocked(); err != nil {
			return err
		}
	}
	oldRT := a.runtimes[name]
	a.cfg.Providers[name] = pc
	if err := a.saveLocked(); err != nil {
		a.cfg.Providers[name] = oldPC
		if !exists {
			delete(a.cfg.Providers, name)
		}
		if wasRunning {
			_ = a.startGatewayLocked()
		}
		return err
	}
	if oldRT != nil {
		oldRT.Stop()
	}
	rt, err := providers.NewRuntime(a.cfg, name, pc, a.reg)
	if err != nil {
		a.cfg.Providers[name] = oldPC
		if !exists {
			delete(a.cfg.Providers, name)
		}
		_ = a.saveLocked()
		if wasRunning {
			_ = a.startGatewayLocked()
		}
		return err
	}
	a.reg.ReplaceProvider(name, nil)
	a.runtimes[name] = rt
	rt.SetCatalogChangeHook(a.onCodexCatalogChangeLocked)
	delete(a.catalogErrs, name)
	delete(a.quotas, name)
	a.syncCodexCatalogLocked()
	a.refreshQuotasLocked()
	a.checkinSvc.Wake()
	if wasRunning {
		if err := a.startGatewayLocked(); err != nil {
			return err
		}
	}
	return nil
}
