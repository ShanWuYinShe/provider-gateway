package desktopapp

import (
	"fmt"
	"sort"
	"strings"

	"providergateway/internal/registry"
)

func (a *App) syncProviderLocked(name string) {
	rt := a.runtimes[name]
	if rt == nil {
		return
	}
	rt.SetConfig(a.cfg.Providers[name])
	a.reg.ReplaceProvider(name, a.modelsWithDisplayAliases(rt.LiveModels()))
	a.syncCodexCatalogLocked()
}

// modelsWithDisplayAliases 将用户的展示别名注入实时模型目录；
// 别名只影响 DisplayName，不影响模型 id 与路由。
func (a *App) modelsWithDisplayAliases(models []registry.Model) []registry.Model {
	for i := range models {
		models[i].DisplayAlias = strings.TrimSpace(a.cfg.ModelDisplayNames[models[i].PublicID()])
	}
	return models
}

func (a *App) refreshAllDisplayAliasesLocked() {
	a.reg.SetAliases(a.cfg.Aliases)
	a.reg.SetDisplayAliases(a.cfg.ModelDisplayNames)
	for name, rt := range a.runtimes {
		rt.SetConfig(a.cfg.Providers[name])
		a.reg.ReplaceProvider(name, a.modelsWithDisplayAliases(rt.LiveModels()))
	}
	a.syncCodexCatalogLocked()
	a.maybeSyncHarnessesLocked()
}

// SetModelDisplayName 设置或清除某个模型的展示别名（空字符串恢复默认名）。
// 别名按 provider/model 保存，不改写模型 id、激活列表或费率后缀。
func (a *App) SetModelDisplayName(publicID string, alias string) error {
	publicID = strings.TrimSpace(publicID)
	alias = strings.TrimSpace(alias)
	a.mu.Lock()
	defer a.mu.Unlock()
	// GetState 展示的是完整目录（含未勾选的模型），别名编辑应按同一范围校验。
	if _, ok := a.findModelLocked(publicID); !ok {
		return fmt.Errorf("unknown model %q", publicID)
	}
	if alias != "" {
		if a.cfg.ModelDisplayNames == nil {
			a.cfg.ModelDisplayNames = map[string]string{}
		}
		a.cfg.ModelDisplayNames[publicID] = alias
	} else {
		delete(a.cfg.ModelDisplayNames, publicID)
	}
	if err := a.saveLocked(); err != nil {
		return err
	}
	a.refreshAllDisplayAliasesLocked()
	return nil
}

func (a *App) SetModelEnabled(provider, modelID string, enabled bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	rt, ok := a.runtimes[provider]
	if !ok {
		return fmt.Errorf("unknown provider %q", provider)
	}
	pc := a.cfg.Providers[provider]
	all := rt.AllModels()
	found := false
	for _, m := range all {
		if m.ID == modelID {
			found = true
		}
	}
	if !found {
		return fmt.Errorf("unknown model %s/%s", provider, modelID)
	}
	var current []string
	if pc.Models == nil {
		for _, m := range all {
			current = append(current, m.ID)
		}
	} else {
		current = append([]string{}, pc.Models...)
	}
	has := false
	for _, id := range current {
		if id == modelID {
			has = true
		}
	}
	if enabled && !has {
		current = append(current, modelID)
	}
	if !enabled && has {
		next := make([]string, 0, len(current))
		for _, id := range current {
			if id != modelID {
				next = append(next, id)
			}
		}
		current = next
	}
	if current == nil {
		current = []string{}
	}
	order := map[string]int{}
	for i, m := range all {
		order[m.ID] = i
	}
	sort.Slice(current, func(i, j int) bool { return order[current[i]] < order[current[j]] })
	pc.Models = current
	a.cfg.Providers[provider] = pc
	if err := a.saveLocked(); err != nil {
		return err
	}
	a.syncProviderLocked(provider)
	a.syncCodexCatalogLocked()
	a.maybeSyncHarnessesLocked()
	return nil
}

func (a *App) SetAllModelsEnabled(provider string, enabled bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	rt, ok := a.runtimes[provider]
	if !ok {
		return fmt.Errorf("unknown provider %q", provider)
	}
	pc := a.cfg.Providers[provider]
	if enabled {
		all := rt.AllModels()
		pc.Models = make([]string, 0, len(all))
		for _, model := range all {
			pc.Models = append(pc.Models, model.ID)
		}
	} else {
		pc.Models = []string{}
	}
	a.cfg.Providers[provider] = pc
	if err := a.saveLocked(); err != nil {
		return err
	}
	a.syncProviderLocked(provider)
	a.syncCodexCatalogLocked()
	a.maybeSyncHarnessesLocked()
	return nil
}

// SetEnabledModels replaces this provider's enabled-model whitelist in one shot.
func (a *App) SetEnabledModels(provider string, ids []string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	rt, ok := a.runtimes[provider]
	if !ok {
		return fmt.Errorf("unknown provider %q", provider)
	}
	all := rt.AllModels()
	allowed := make(map[string]bool, len(all))
	for _, m := range all {
		allowed[m.ID] = true
	}
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !allowed[id] {
			return fmt.Errorf("unknown model %s/%s", provider, id)
		}
		want[id] = true
	}
	chosen := make([]string, 0, len(want))
	for _, m := range all {
		if want[m.ID] {
			chosen = append(chosen, m.ID)
		}
	}
	pc := a.cfg.Providers[provider]
	pc.Models = chosen
	a.cfg.Providers[provider] = pc
	if err := a.saveLocked(); err != nil {
		return err
	}
	a.syncProviderLocked(provider)
	a.syncCodexCatalogLocked()
	a.maybeSyncHarnessesLocked()
	return nil
}
