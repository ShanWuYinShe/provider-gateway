<script>
  import { ui, setView, selectProvider, enabledCountOf, openPresetDialog } from './store.svelte.js';
  import { providerTypeLabel } from './utils.js';
  import Icon from './Icon.svelte';
  import BrandMark from './BrandMark.svelte';

  function providerCountText() {
    return String((ui.state?.providers || []).length);
  }
  function quotaOkCount() {
    return (ui.state?.providers || []).filter((p) => p.quota && p.quota.status === 'ok').length;
  }
  function requestCount() {
    const n = ui.state?.monitoring?.totalRequests || 0;
    return n >= 1000 ? (n / 1000).toFixed(n >= 10000 ? 0 : 1) + 'k' : String(n);
  }
  function footerText() {
    const st = ui.state;
    if (!st) return '';
    let text = '配置文件: ' + st.configPath;
    if (st.codexCatalogErr) text += ' · Codex 模型目录同步失败: ' + st.codexCatalogErr;
    else if (st.codexCatalogCount > 0) text += ' · Codex 模型目录 ' + st.codexCatalogCount + ' 个（自动同步）';
    return text;
  }
  function onTabKeydown(ev) {
    if (ev.altKey || ev.ctrlKey || ev.metaKey) return;
    const tabs = Array.from(ev.currentTarget.querySelectorAll('[role="tab"]'));
    const i = tabs.indexOf(document.activeElement);
    if (i < 0) return;
    let j = i;
    if (ev.key === 'ArrowRight' || ev.key === 'ArrowDown') j = (i + 1) % tabs.length;
    else if (ev.key === 'ArrowLeft' || ev.key === 'ArrowUp') j = (i - 1 + tabs.length) % tabs.length;
    else if (ev.key === 'Home') j = 0;
    else if (ev.key === 'End') j = tabs.length - 1;
    else return;
    ev.preventDefault();
    const next = tabs[j];
    selectProvider(next.getAttribute('data-provider'));
    next.focus();
  }
</script>

<aside class="sidebar" aria-label="渠道导航与网关设置">
  <div class="brand">
    <div class="logo" aria-hidden="true">
      <BrandMark size={22} />
    </div>
    <div class="brand-text">
      <div class="title">Provider Gateway</div>
      <div class="subtitle" id="statsText">
        {#if ui.state}{ui.state.providers.length} 个渠道 · 已启用 {ui.state.enabledCount} / {ui.state.totalCount} 模型{:else}加载中…{/if}
      </div>
    </div>
  </div>

  <div class="sidebar-channels">
    <div class="section-head"><span class="section-title">渠道</span><span class="section-hint" id="providerCountText">{providerCountText()}</span></div>
    <div class="providers-scroll">
      <div id="providerTabs" class="provider-tabs" role="tablist" aria-label="Provider 渠道" aria-orientation="vertical" tabindex="-1" onkeydown={onTabKeydown}>
        {#each ui.state?.providers || [] as p, index (p.name)}
          <button type="button" role="tab" id={'provider-tab-' + index}
            class={"provider-tab" + (p.name === ui.activeProvider && ui.activeView === 'providers' ? " is-active" : "") + (!p.enabled ? " is-off" : "")}
            aria-selected={p.name === ui.activeProvider && ui.activeView === 'providers' ? 'true' : 'false'} aria-controls="providerPanel"
            tabindex={p.name === ui.activeProvider && ui.activeView === 'providers' ? '0' : '-1'} data-action="select-provider" data-provider={p.name}
            aria-label={p.name + '，' + (p.enabled ? '已启用' : '已停用') + '，已启用 ' + enabledCountOf(p) + ' / 共 ' + (p.models || []).length + ' 个模型'} title={p.name + '，' + (p.enabled ? '已启用' : '已停用') + '，已启用 ' + enabledCountOf(p) + ' / 共 ' + (p.models || []).length + ' 个模型'} onclick={() => selectProvider(p.name)}>
            <span class="tab-dot" aria-hidden="true"></span>
            <span class="tab-info">
              <span class="tab-name">{p.name}</span>
              <span class="tab-type">{providerTypeLabel(p)}{#if !p.enabled} · <span class="tab-off-dot">已停用</span>{/if}</span>
            </span>
            <span class="tab-count" title="已启用 / 总数">{enabledCountOf(p)}/{(p.models || []).length}</span>
          </button>
        {/each}
      </div>
    </div>
    <div class="sidebar-add-actions">
      <button id="btnAddEndpoint" type="button" class="btn-add-endpoint" aria-label="添加渠道或自定义 API 端点" onclick={() => openPresetDialog()}>
        <span class="add-icon" aria-hidden="true"><Icon name="plus" size={16} /></span>
        <span class="add-text">
          <span class="add-title">添加渠道</span>
          <span class="add-sub">内置预设 / 自定义端点</span>
        </span>
      </button>
    </div>
  </div>

  <div class="sidebar-fixed">
    <div class="workspace-block">
      <div class="section-head"><span class="section-title">工作区</span></div>
      <div class="workspace-nav">
        <button id="btnOpenQuotas" type="button" class={"sidebar-nav-btn" + (ui.activeView === 'quotas' ? " is-active" : "")} aria-current={ui.activeView === 'quotas' ? 'page' : undefined} onclick={() => setView('quotas')}>
          <span class="nav-icon" aria-hidden="true"><Icon name="card" size={16} /></span>
          <span class="add-text">
            <span class="add-title">额度总览</span>
            <span class="add-sub">各 Provider 剩余额度</span>
          </span>
          <span id="quotaOkCount" class="nav-count" title="当前额度正常的渠道数">{quotaOkCount()}</span>
        </button>
        <button id="btnOpenMonitor" type="button" class={"sidebar-nav-btn" + (ui.activeView === 'monitor' ? " is-active" : "")} aria-current={ui.activeView === 'monitor' ? 'page' : undefined} onclick={() => setView('monitor')}>
          <span class="nav-icon" aria-hidden="true"><Icon name="activity" size={16} /></span>
          <span class="add-text">
            <span class="add-title">调用监控</span>
            <span class="add-sub">缓存命中 · 最近请求</span>
          </span>
          <span class="nav-count" title="累计已观测请求数">{requestCount()}</span>
        </button>
        <button id="btnOpenExports" type="button" class={"sidebar-nav-btn" + (ui.activeView === 'exports' ? " is-active" : "")} aria-current={ui.activeView === 'exports' ? 'page' : undefined} onclick={() => setView('exports')}>
          <span class="nav-icon" aria-hidden="true"><Icon name="download" size={16} /></span>
          <span class="add-text">
            <span class="add-title">Harness 导出</span>
            <span class="add-sub">Codex · DSH 模型文件</span>
          </span>
          <span id="exportEnabledCount" class="nav-count" title="当前已启用模型数">{ui.state?.enabledCount || 0}</span>
        </button>
        <button id="btnOpenSettings" type="button" class={"sidebar-nav-btn" + (ui.activeView === 'settings' ? " is-active" : "")} aria-current={ui.activeView === 'settings' ? 'page' : undefined} onclick={() => setView('settings')}>
          <span class="nav-icon" aria-hidden="true"><Icon name="settings" size={16} /></span>
          <span class="add-text">
            <span class="add-title">设置</span>
            <span class="add-sub">网关 · 上游代理</span>
          </span>
          <span class={"nav-count" + (ui.state?.proxy ? " nav-count-accent" : "")} title={ui.state?.proxy ? '已启用自定义上游代理' : '跟随系统环境代理'}>
            {ui.state?.proxy ? '代理' : '—'}
          </span>
        </button>
      </div>
    </div>

    <div class="settings-block">
      <div class="sidebar-foot">
        <div class="protocol-note">入站协议：Chat · Anthropic · Responses</div>
        <div class="footer" id="configPathText" title={footerText()}>{footerText()}</div>
      </div>
    </div>
  </div>
</aside>
