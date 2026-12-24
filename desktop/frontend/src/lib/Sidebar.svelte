<script>
  import { ui, refresh, setView, selectProvider, enabledCountOf, showError } from './store.svelte.js';
  import { esc, providerTypeLabel } from './utils.js';
  import Icon from './Icon.svelte';
  import BrandMark from './BrandMark.svelte';

  let listenInput = $state('');
  let previousListen = '';

  $effect(() => {
    const st = ui.state;
    if (!st) return;
    if (listenInput === '' || listenInput === previousListen) listenInput = st.listen;
    previousListen = st.listen;
  });

  async function toggleGatewayKey() {
    const show = !ui.gatewayKeyVisible;
    if (show && !ui.gatewayKey && ui.state?.gatewayKeySet) {
      try { ui.gatewayKey = await window.go.main.App.GetGatewayAPIKey(); }
      catch (e) { await showError('读取网关密钥失败', e); return; }
    }
    ui.gatewayKeyVisible = show;
  }
  async function saveGatewayKey() {
    const value = ui.gatewayKey.trim();
    try {
      await window.go.main.App.SetGatewayAPIKey(value);
      ui.gatewayKey = '';
      ui.gatewayKeyVisible = false;
      await refresh();
    } catch (e) { await showError('设置网关密钥失败', e); }
  }
  function providerCountText() {
    return (ui.state?.providers || []).length;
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
  function openEndpointDialog() {
    ui.endpointEditingName = null;
    ui.endpointError = '';
    ui.endpointForm = {
      name: '', baseUrl: '', protocols: ['openai'], protocolUrls: {},
      modelsUrl: '', quotaUrl: '', quotaFormat: '', apiKey: ''
    };
    ui.endpointDialogOpen = true;
  }
  function toggleProtocol(proto, checked) {
    const current = ui.endpointForm.protocols || [];
    ui.endpointForm.protocols = checked ? [...current, proto] : current.filter((p) => p !== proto);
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
    selectProvider(tabs[j].getAttribute('data-provider'));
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
        {#if ui.state}{ui.state.providers.length} 个渠道 · 已启用 {ui.state.enabledCount} / {ui.state.totalCount} 个模型{:else}加载中…{/if}
      </div>
    </div>
  </div>

  <div class="sidebar-scroll">
  <div class="sidebar-block providers-block">
    <div class="section-head">
      <span class="section-title">渠道</span>
      <span class="section-hint" id="providerCountText">{providerCountText()}</span>
    </div>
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
    <button id="btnAddEndpoint" type="button" class="btn-add-endpoint" aria-label="添加自定义 API 端点" onclick={openEndpointDialog}>
      <span class="add-icon" aria-hidden="true"><Icon name="plus" size={16} /></span>
      <span class="add-text">
        <span class="add-title">添加自定义端点</span>
        <span class="add-sub">OpenAI / Anthropic / Responses</span>
      </span>
    </button>
  </div>

  <div class="sidebar-block workspace-block">
    <div class="section-head"><span class="section-title">工作区</span></div>
    <div class="workspace-nav">
      <button id="btnOpenQuotas" type="button" class={"sidebar-nav-btn" + (ui.activeView === 'quotas' ? " is-active" : "")} aria-current={ui.activeView === 'quotas' ? 'page' : undefined} aria-label="打开各 Provider 额度总览" onclick={() => setView('quotas')}>
        <span class="nav-icon" aria-hidden="true"><Icon name="card" size={16} /></span>
        <span class="add-text">
          <span class="add-title">额度总览</span>
          <span class="add-sub">各 Provider 剩余额度</span>
        </span>
        <span id="quotaOkCount" class="nav-count hidden" title="当前额度正常的渠道数">{quotaOkCount()}</span>
      </button>
      <button id="btnOpenMonitor" type="button" class={"sidebar-nav-btn" + (ui.activeView === 'monitor' ? " is-active" : "")} aria-current={ui.activeView === 'monitor' ? 'page' : undefined} aria-label="打开 Provider 调用监控" onclick={() => setView('monitor')}>
        <span class="nav-icon" aria-hidden="true"><Icon name="activity" size={16} /></span>
        <span class="add-text">
          <span class="add-title">调用监控</span>
          <span class="add-sub">缓存命中 · 最近请求</span>
        </span>
        <span class="nav-count" title="累计已观测请求数">{requestCount()}</span>
      </button>
      <button id="btnOpenExports" type="button" class={"sidebar-nav-btn" + (ui.activeView === 'exports' ? " is-active" : "")} aria-current={ui.activeView === 'exports' ? 'page' : undefined} aria-label="打开 Harness 模型文件导出" onclick={() => setView('exports')}>
        <span class="nav-icon" aria-hidden="true"><Icon name="download" size={16} /></span>
        <span class="add-text">
          <span class="add-title">Harness 导出</span>
          <span class="add-sub">Codex · DSH 模型文件</span>
        </span>
        <span id="exportEnabledCount" class="nav-count" title="当前已启用模型数">{ui.state?.enabledCount || 0}</span>
      </button>
    </div>
  </div>

  <div class="sidebar-block settings-block">
    <details class="settings-details" id="gatewaySettings">
      <summary class="settings-summary"><span>网关设置</span><span class="settings-chevron" aria-hidden="true"></span></summary>
      <div class="settings-body">
        <div class="setting-row">
          <label class="field" for="listenInput"><span>监听地址</span></label>
          <div class="input-group">
            <input id="listenInput" type="text" spellcheck="false" autocomplete="off" bind:value={listenInput} />
            <button id="btnListen" type="button" class="btn btn-small" aria-label="保存监听地址" onclick={async () => {
              try { await window.go.main.App.SetListen(listenInput); await refresh(); }
              catch (e) { await showError('设置监听地址失败', e); }
            }}>保存</button>
          </div>
        </div>
        <div class="setting-row">
          <div class="field-row">
            <label class="field" for="keyInput"><span>网关密钥</span></label>
            <span class={"key-status " + (ui.state?.gatewayKeySet ? "is-set" : "is-unset")}>
              {ui.state?.gatewayKeySet ? '已配置' : '未配置'}
            </span>
          </div>
          <div class="input-group">
            <div class={"key-input-wrap" + (ui.state?.gatewayKeySet ? " has-toggle" : "")}>
              <input id="keyInput" type={ui.gatewayKeyVisible ? 'text' : 'password'} autocomplete="off" spellcheck="false" data-gateway-key
                placeholder={ui.state?.gatewayKeySet ? '••••••••••••' : '未设置，输入新的网关密钥'}
                bind:value={ui.gatewayKey} />
              {#if ui.state?.gatewayKeySet}
                <button type="button" class={"key-reveal" + (ui.gatewayKeyVisible ? " is-visible" : "")}
                  data-action="toggle-gateway-key"
                  aria-label={ui.gatewayKeyVisible ? '隐藏网关密钥' : '显示网关密钥'}
                  aria-pressed={ui.gatewayKeyVisible ? 'true' : 'false'}
                  title={ui.gatewayKeyVisible ? '隐藏密钥' : '显示密钥'}
                  onclick={toggleGatewayKey}>
                  <Icon name={ui.gatewayKeyVisible ? 'eyeOff' : 'eye'} size={15} />
                </button>
              {/if}
            </div>
            <button id="btnKey" type="button" class="btn btn-small" aria-label="保存网关密钥" onclick={saveGatewayKey}>保存</button>
          </div>
        </div>
      </div>
    </details>
    <div class="sidebar-foot">
      <div class="protocol-note">入站协议：Chat · Anthropic · Responses</div>
      <div class="footer" id="configPathText" title={footerText()}>{footerText()}</div>
    </div>
  </div>
  </div>
</aside>
