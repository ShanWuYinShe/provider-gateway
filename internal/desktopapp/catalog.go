package desktopapp

import (
	"fmt"
	"slices"
	"strings"

	"providergateway/internal/providers"
)

func cloneStringMap(src map[string]string) map[string]string {
	if src == nil {
		return nil
	}
	out := make(map[string]string, len(src))
	for key, value := range src {
		out[key] = value
	}
	return out
}

func cloneIntMap(src map[string]int) map[string]int {
	if src == nil {
		return nil
	}
	out := make(map[string]int, len(src))
	for key, value := range src {
		out[key] = value
	}
	return out
}

// reconcileCatalogConfigLocked 仅在成功取得上游目录后调用。目录是模型有效性的
// 唯一判据：清理已失效的激活项、展示别名和完整模型名路由别名，但保留仍然有效的项。
func (a *App) reconcileCatalogConfigLocked(provider string) error {
	rt := a.runtimes[provider]
	if rt == nil {
		return nil
	}
	models := rt.AllModels()
	valid := make(map[string]bool, len(models))
	for _, model := range models {
		valid[model.ID] = true
	}
	pc := a.cfg.Providers[provider]
	oldModels := pc.Models
	oldDisplayNames := cloneStringMap(a.cfg.ModelDisplayNames)
	oldAliases := cloneStringMap(a.cfg.Aliases)
	oldContextWindows := cloneIntMap(a.cfg.Desktop.ModelContextWindows)
	changed := false

	next := make([]string, 0, len(models))
	seen := make(map[string]bool, len(models))
	if pc.Models == nil {
		// nil 表示目录尚未取得的初始阶段。成功拿到目录后，把“全部激活”
		// 展开成明确的激活列表，后续新增模型不再自动激活。
		for _, model := range models {
			if model.ID != "" && !seen[model.ID] {
				seen[model.ID] = true
				next = append(next, model.ID)
			}
		}
	} else {
		for _, id := range pc.Models {
			if !valid[id] || seen[id] {
				changed = true
				continue
			}
			seen[id] = true
			next = append(next, id)
		}
	}
	if pc.Models == nil || !slices.Equal(pc.Models, next) {
		changed = true
	}
	pc.Models = next

	providerPrefix := provider + "/"
	for publicID := range a.cfg.ModelDisplayNames {
		id, ok := strings.CutPrefix(publicID, providerPrefix)
		if ok && !valid[id] {
			delete(a.cfg.ModelDisplayNames, publicID)
			changed = true
		}
	}
	for alias, target := range a.cfg.Aliases {
		id, ok := strings.CutPrefix(target, providerPrefix)
		if ok && !valid[id] {
			delete(a.cfg.Aliases, alias)
			changed = true
		}
	}
	// 上下文档位同样按 provider/model 存：模型从目录里消失后，它的档位既不该继续留在
	// 配置里（模型已不存在，界面也无法再清除），也不能影响其它渠道的同名键。
	for publicID := range a.cfg.Desktop.ModelContextWindows {
		id, ok := strings.CutPrefix(publicID, providerPrefix)
		if ok && !valid[id] {
			delete(a.cfg.Desktop.ModelContextWindows, publicID)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	a.cfg.Providers[provider] = pc
	if err := a.saveLocked(); err != nil {
		pc.Models = oldModels
		a.cfg.Providers[provider] = pc
		a.cfg.ModelDisplayNames = oldDisplayNames
		a.cfg.Aliases = oldAliases
		a.cfg.Desktop.ModelContextWindows = oldContextWindows
		return fmt.Errorf("保存模型目录清理结果: %w", err)
	}
	return nil
}

func (a *App) onCatalogFetchedLocked(provider string) error {
	if err := a.reconcileCatalogLocked(provider); err != nil {
		return err
	}
	// 自动导出仍严格遵守 harness 的 autoSync 开关，不能因后台刷新无条件写文件。
	a.maybeSyncHarnessesLocked()
	return nil
}

// reconcileCatalogLocked 目录拉取完成后的收尾：清掉失效的模型勾选、刷新别名。
//
// 它不碰用户文件：构造期（desktopapp.New）只做这一步，
// 已应用配置的同步交给桌面层启动时做（SyncAppliedHarnesses）。
func (a *App) reconcileCatalogLocked(provider string) error {
	if _, ok := a.runtimes[provider]; !ok {
		return nil
	}
	if err := a.reconcileCatalogConfigLocked(provider); err != nil {
		return err
	}
	if rt := a.runtimes[provider]; rt != nil {
		rt.SetConfig(a.cfg.Providers[provider])
	}
	// runtime 已在拉取成功后替换注册表模型；这里只同步可能被清理的别名配置。
	a.reg.SetAliases(a.cfg.Aliases)
	a.reg.SetDisplayAliases(a.cfg.ModelDisplayNames)
	return nil
}

func (a *App) catalogRefreshHook(provider string) func() error {
	return func() error {
		// 回写前先登记：关闭期间的新回写直接跳过，正在进行的回写会被等待。
		if !a.beginCatalogHook() {
			return nil
		}
		defer a.endCatalogHook()
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.onCatalogFetchedLocked(provider)
	}
}

// beginCatalogHook 登记一次后台目录回写；应用关闭后不再接受新的回写。
func (a *App) beginCatalogHook() bool {
	a.hookMu.Lock()
	defer a.hookMu.Unlock()
	if a.hookStop {
		return false
	}
	a.hookCount++
	return true
}

func (a *App) endCatalogHook() {
	a.hookMu.Lock()
	a.hookCount--
	if a.hookCount <= 0 && a.hookCond != nil {
		a.hookCond.Broadcast()
	}
	a.hookMu.Unlock()
}

// StopBackgroundWrites 停止后台目录回写，并等待正在进行的回写结束。
// 桌面端退出与测试清理都靠它避免「进程/临时目录已经没了，后台还在写配置」。
func (a *App) StopBackgroundWrites() {
	a.hookMu.Lock()
	a.hookStop = true
	for a.hookCount > 0 && a.hookCond != nil {
		a.hookCond.Wait()
	}
	a.hookMu.Unlock()
}

// installCatalogRefreshHookLocked 在 runtime 已启动刷新时补齐“回调晚于首次成功请求”
// 的竞态；调用方需持有 a.mu。
func (a *App) installCatalogRefreshHookLocked(provider string, rt *providers.Runtime) {
	rt.SetCatalogChangeHook(a.catalogRefreshHook(provider))
	if rt.CatalogFetched() {
		if err := a.onCatalogFetchedLocked(provider); err != nil {
			a.catalogErrs[provider] = err.Error()
		}
	}
}

func (a *App) RefreshCatalog(provider string) (int, error) {
	a.mu.Lock()
	rt, ok := a.runtimes[provider]
	a.mu.Unlock()
	if !ok {
		return 0, fmt.Errorf("unknown provider %q", provider)
	}
	n, err := rt.RefreshCatalog()
	a.mu.Lock()
	if err != nil {
		a.catalogErrs[provider] = err.Error()
	} else {
		delete(a.catalogErrs, provider)
	}
	a.maybeSyncHarnessesLocked()
	a.mu.Unlock()
	return n, err
}

func (a *App) CheckCredential(provider string) (string, error) {
	a.mu.Lock()
	rt, ok := a.runtimes[provider]
	a.mu.Unlock()
	if !ok {
		return "", fmt.Errorf("unknown provider %q", provider)
	}
	return rt.CheckCredential()
}
