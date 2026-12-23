<script>
  import { ui, refresh, call, enabledCountOf, providerSearchMatches, providerVisibleModels, clearProviderSearch, copyText, MODEL_PAGE_SIZE } from './store.svelte.js';
  import { fmtCtx, providerTypeLabel } from './utils.js';
  import Icon from './Icon.svelte';

  let activeIndex = $derived((ui.state?.providers || []).findIndex((p) => p.name === ui.activeProvider));
  let activeProviderObj = $derived((ui.state?.providers || [])[activeIndex] || null);
  let toolbarStats = $derived.by(() => {
    const p = activeProviderObj;
    if (!p) return null;
    const total = (p.models || []).length;
    const enabled = enabledCountOf(p);
    const query = (ui.providerSearchText[p.name] || '').trim();
    const visible = providerVisibleModels(p).length;
    const matches = providerSearchMatches(p);
    const allMatchedEnabled = matches.every((m) => m.enabled);
    const onlyDisabled = allMatchedEnabled && enabled === matches.length;
    return { total, enabled, query, visible, matches, allMatchedEnabled, onlyDisabled };
  });
  function shownModels(p) {
    return providerVisibleModels(p).slice(0, ui.modelLimit);
  }
  function remainingModels(p) {
    return providerVisibleModels(p).length - shownModels(p).length;
  }
  async function toggleProviderKey(ev, p) {
    const input = ev.currentTarget.closest('section').querySelector('input[data-provider-key]');
    if (!input) return;
    const show = input.type === 'password';
    if (show && !input.value && !input.dataset.keyLoaded && p.apiKeySet) {
      try {
        input.value = await window.go.main.App.GetProviderAPIKey(p.name);
        input.dataset.keyLoaded = '1';
      } catch (e) { ui.credText[p.name] = '读取上游密钥失败: ' + e; return; }
    }
    ui.keyVisible[p.name] = show;
    input.type = show ? 'text' : 'password';
    input.focus();
  }
  async function saveProviderKey(ev, p) {
    const input = ev.currentTarget.closest('section').querySelector('input[data-provider-key]');
    let value = input ? input.value.trim() : '';
    if (input && !value && !input.dataset.keyLoaded && p.apiKeySet) {
      try {
        input.value = await window.go.main.App.GetProviderAPIKey(p.name);
        input.dataset.keyLoaded = '1';
        value = input.value.trim();
      } catch (e) { ui.credText[p.name] = '读取上游密钥失败: ' + e; return; }
    }
    try {
      await window.go.main.App.SetProviderAPIKey(p.name, value);
      delete ui.keyVisible[p.name];
      if (input) input.value = '';
      await refresh();
      const updated = (ui.state?.providers || []).find((x) => x.name === p.name);
      ui.credText[p.name] = value ? '上游密钥已保存'
        : updated?.apiKeyFromEnv ? '已清除配置中的上游密钥，当前仍使用环境变量 ' + updated.apiKeyFromEnv
        : updated?.apiKeySet ? '上游密钥已保存' : '上游密钥已清除';
    } catch (e) { ui.credText[p.name] = '保存密钥失败: ' + e; }
  }
  async function refreshCatalog(ev, p) {
    ev.currentTarget.disabled = true;
    try {
      const n = await window.go.main.App.RefreshCatalog(p.name);
      ui.credText[p.name] = '模型目录已刷新' + (typeof n === 'number' ? '（' + n + ' 个模型）' : '');
    } catch (e) { ui.credText[p.name] = '刷新失败: ' + (e?.message || e); }
    ev.currentTarget.disabled = false;
    await refresh();
  }
  async function checkCred(p) {
    try { ui.credText[p.name] = await window.go.main.App.CheckCredential(p.name); }
    catch (e) { ui.credText[p.name] = '登录态异常: ' + (e?.message || e); }
  }
  async function deleteEndpoint(p) {
    if (!confirm('删除自定义端点 ' + p.name + '？其模型与 URL 配置一并移除。')) return;
    try { await window.go.main.App.DeleteCustomEndpoint(p.name); }
    catch (e) { alert('删除失败: ' + e); return; }
    if (ui.activeProvider === p.name) ui.activeProvider = '';
    delete ui.providerSearchText[p.name];
    await refresh();
  }
  async function enableFiltered(p, only) {
    const matches = providerSearchMatches(p);
    if (!matches.length) return;
    const all = p.models || [];
    let ids;
    if (only) {
      const otherCount = all.length - matches.length;
      if (otherCount > 0 && !confirm('将在 ' + p.name + ' 中只启用当前搜索匹配的 ' + matches.length + ' 个模型，并停用其余 ' + otherCount + ' 个模型。继续？')) return;
      ids = matches.map((m) => m.id);
    } else {
      ids = all.filter((m) => m.enabled || matches.some((x) => x.id === m.id)).map((m) => m.id);
    }
    try {
      await window.go.main.App.SetEnabledModels(p.name, ids);
      ui.credText[p.name] = only ? '已只启用 ' + matches.length + ' 个搜索匹配模型' : '已启用 ' + matches.length + ' 个搜索匹配模型';
    } catch (e) { ui.credText[p.name] = '启用失败: ' + e; }
    await refresh();
  }
  function openEndpointDialog(p) {
    const ep = p.endpoint || {};
    ui.endpointEditingName = p.name;
    ui.endpointError = '';
    ui.endpointForm = {
      name: p.name, baseUrl: ep.baseUrl || '', protocols: ep.protocols || ['openai'],
      protocolUrls: ep.protocolUrls || {}, modelsUrl: ep.modelsUrl || '',
      quotaUrl: ep.quotaUrl || '', quotaFormat: ep.quotaFormat ? JSON.stringify(ep.quotaFormat, null, 2) : '', apiKey: ''
    };
    ui.endpointDialogOpen = true;
  }
  function publicId(p, m) {
    const full = String(m.publicId == null ? (p.name + '/' + m.id) : m.publicId);
    const prefix = p.name + '/';
    return full.startsWith(prefix) ? full.slice(prefix.length) : full;
  }
  function formatLabels(formats) {
    const labels = { openai: 'OpenAI', anthropic: 'Anthropic', responses: 'Responses' };
    return (formats || []).map((f) => labels[f] || f);
  }
  function endpointInfo(p) {
    const ep = p.endpoint;
    if (!ep) return null;
    const labels = { openai: 'OpenAI', anthropic: 'Anthropic', responses: 'Responses' };
    const protos = (ep.protocols || []).map((x) => labels[x] || x).join(' · ') || '—';
    const base = (ep.baseUrl || '').replace(/\/+$/, '');
    const modelUrl = ep.modelsUrl || (base + '/models');
    const overrides = Object.entries(ep.protocolUrls || {}).map(([x, u]) => (labels[x] || x) + ' · ' + u).join('；');
    const keys = ep.quotaFormat ? Object.keys(ep.quotaFormat).filter((k) => k !== 'label' && k !== 'unit') : [];
    return { protos, modelUrl, overrides, quota: ep.quotaFormat ? '自定义 · ' + keys.join(' / ') : '未配置（原文输出）' };
  }
</script>

<div class="workspace-toolbar">
  <label class="search-field" for="searchInput">
    <span class="search-icon" aria-hidden="true">
      <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"><circle cx="11" cy="11" r="7"/><path d="m20 20-3.6-3.6"/></svg>
    </span>
    <input id="searchInput" type="text" placeholder={ui.activeProvider ? '搜索 ' + ui.activeProvider + ' 的模型名…' : '搜索模型名…'}
      spellcheck="false" autocomplete="off"
      bind:value={ui.searchText}
      oninput={() => { if (ui.activeProvider) ui.providerSearchText[ui.activeProvider] = ui.searchText; ui.modelLimit = MODEL_PAGE_SIZE; }}
      onkeydown={(ev) => { if (ev.key === 'Escape' && ui.searchText) clearProviderSearch(); }} />
    <button id="btnClearSearch" type="button" class="search-clear" class:hidden={!ui.searchText} aria-label="清除搜索" title="清除搜索" onclick={(ev) => { ev.preventDefault(); clearProviderSearch(); }}>
      <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><path d="M18 6 6 18M6 6l12 12"/></svg>
    </button>
  </label>
  <label class="filter-toggle" title="只显示当前渠道已启用的模型">
    <input id="enabledOnlyToggle" type="checkbox" bind:checked={ui.onlyEnabled} onchange={() => {
      try { localStorage.setItem('providerGateway.onlyEnabled', ui.onlyEnabled ? '1' : '0'); } catch {}
      ui.modelLimit = MODEL_PAGE_SIZE;
    }} />
    <span class="switch-track" aria-hidden="true"></span>
    <span class="filter-toggle-text">只显示已启用</span>
  </label>
  <div class="toolbar-meta">
    <span id="modelSummaryText" class="summary-text" aria-live="polite">
      {#if toolbarStats}
        {@const s = toolbarStats}
        {#if s.query}搜索 “{s.query}” · {/if}{#if ui.onlyEnabled}仅已启用 · {/if}
        {#if s.query || ui.onlyEnabled}匹配 <b>{s.visible}</b> 个 · 已启用 <b>{s.enabled}</b> / {s.total}{:else}共 <b>{s.total}</b> 个模型{/if}
      {/if}
    </span>
    <span id="filterActions" class="filter-actions">
      {#if toolbarStats && toolbarStats.query && toolbarStats.matches.length}
        <button class="btn btn-small" disabled={toolbarStats.allMatchedEnabled} onclick={() => enableFiltered(activeProviderObj, false)}>启用筛选结果</button>
        <button class="btn btn-small" disabled={toolbarStats.onlyDisabled} onclick={() => enableFiltered(activeProviderObj, true)}>只启用筛选结果</button>
      {/if}
    </span>
  </div>
</div>

<div id="providerPanel" class="provider-panel" role="tabpanel" aria-labelledby={activeIndex >= 0 ? 'provider-tab-' + activeIndex : undefined}>
  {#if activeProviderObj}
    {@const p = activeProviderObj}
    {@const all = p.models || []}
    {@const enabled = enabledCountOf(p)}
    {@const noModels = all.length === 0}
    {@const allEnabled = noModels || enabled === all.length}
    {@const noneEnabled = noModels || enabled === 0}
    {@const typeLabel = providerTypeLabel(p)}
    {@const showKeyRow = Boolean((p.keyEnvs && p.keyEnvs.length) || p.type === 'custom' || p.apiKeySet)}
    {@const keyText = !p.apiKeySet ? '未配置' : (p.apiKeyFromEnv ? '已配置 · 环境变量' : '已配置')}
    {@const keyVisibleNow = Boolean(ui.keyVisible[p.name])}
    {@const infos = endpointInfo(p)}
    {@const query = (ui.providerSearchText[p.name] || '').trim()}
    {@const models = shownModels(p)}
    {@const remaining = remainingModels(p)}
    <section class="card provider-card" aria-label={p.name + ' 渠道'}>
      <div class="card-head">
        <div class="p-avatar" aria-hidden="true">{(p.name || '?').slice(0, 1).toUpperCase()}</div>
        <div class="p-identity">
          <div class="p-name-row">
            <span class="p-name">{p.name}</span>
            <span class="chip" class:chip-accent={p.enabled} class:chip-muted={!p.enabled}>{p.enabled ? '已启用' : '已停用'}</span>
          </div>
          <div class="p-sub">
            <span>{typeLabel}</span>
            {#each p.keyEnvs || [] as env}
              <span class="chip chip-code" title={'环境变量回退: ' + env}>{env}</span>
            {/each}
            {#if showKeyRow}
              <span class="chip" class:chip-accent={p.apiKeySet} class:chip-muted={!p.apiKeySet} title={p.apiKeyFromEnv ? '由环境变量 ' + p.apiKeyFromEnv + ' 提供' : ''}>{p.apiKeySet ? '密钥已设' : '未设密钥'}</span>
            {/if}
            <span class="chip chip-muted">已启用 {enabled} / {all.length}</span>
          </div>
          <div class="p-progress" role="img" aria-label={'已启用 ' + enabled + ' 个，共 ' + all.length + ' 个模型，' + (all.length ? Math.round(enabled / all.length * 100) : 0) + '%'}>
            <span style={'width:' + (all.length ? Math.round(enabled / all.length * 100) : 0) + '%'}></span>
          </div>
        </div>
        <span class="spacer"></span>
        <label class="switch" title="启用或停用整个渠道">
          <input type="checkbox" checked={p.enabled} aria-label={'启用渠道 ' + p.name}
            onchange={(ev) => call(() => window.go.main.App.SetProviderEnabled(p.name, ev.currentTarget.checked))} />
          <span class="switch-track" aria-hidden="true"></span>
          <span class="switch-text">渠道启用</span>
        </label>
      </div>

      {#if p.type === 'custom' || p.isWorkBuddy || p.type === 'openai-compatible'}
        <div class="card-actions">
          <div class="actions-left">
            {#if p.type === 'custom'}
              <button class="btn btn-small" onclick={() => openEndpointDialog(p)}><Icon name="edit" size={13} />编辑端点</button>
            {/if}
            {#if p.isWorkBuddy || p.type === 'openai-compatible' || p.type === 'custom'}
              <button class="btn btn-small" onclick={(ev) => refreshCatalog(ev, p)}><Icon name="refresh" size={13} />刷新目录</button>
            {/if}
            {#if p.isWorkBuddy}
              <button class="btn btn-small" onclick={() => checkCred(p)}><Icon name="key" size={13} />检查登录状态</button>
            {/if}
            {#if p.type === 'custom'}
              <button class="btn btn-small btn-danger" onclick={() => deleteEndpoint(p)}><Icon name="trash" size={13} />删除</button>
            {/if}
          </div>
          <div class="actions-right">
            <button class="btn btn-small" disabled={allEnabled} onclick={() => call(() => window.go.main.App.SetAllModelsEnabled(p.name, true))}>全部启用</button>
            <button class="btn btn-small" disabled={noneEnabled} onclick={() => call(() => window.go.main.App.SetAllModelsEnabled(p.name, false))}>全部停用</button>
          </div>
        </div>
      {:else}
        <div class="card-actions card-actions-slim">
          <div class="actions-right">
            <button class="btn btn-small" disabled={allEnabled} onclick={() => call(() => window.go.main.App.SetAllModelsEnabled(p.name, true))}>全部启用</button>
            <button class="btn btn-small" disabled={noneEnabled} onclick={() => call(() => window.go.main.App.SetAllModelsEnabled(p.name, false))}>全部停用</button>
          </div>
        </div>
      {/if}

      {#if showKeyRow}
        <div class="key-row">
          <label class="key-row-label" for={'provider-key-' + p.name}>上游 API 密钥</label>
          <span class="key-status" class:is-set={p.apiKeySet} class:is-unset={!p.apiKeySet} title={p.apiKeyFromEnv ? '环境变量 ' + p.apiKeyFromEnv : ''}>{keyText}</span>
          <div class="key-input-wrap" class:has-toggle={p.apiKeySet}>
            <input id={'provider-key-' + p.name} type={keyVisibleNow ? 'text' : 'password'}
              data-provider-key placeholder={p.apiKeySet ? '••••••••••••' : '未配置，输入新的 API Key'}
              title={p.apiKeySet ? (p.apiKeyFromEnv ? '当前由环境变量 ' + p.apiKeyFromEnv + ' 提供；输入新 Key 可保存到配置并覆盖' : '输入新 Key 可替换；清空并保存 = 清除') : ''}
              autocomplete="off" spellcheck="false" />
            {#if p.apiKeySet}
              <button type="button" class="key-reveal" class:is-visible={keyVisibleNow} data-action="toggle-provider-key" data-provider={p.name}
                aria-label={(keyVisibleNow ? '隐藏 ' : '显示 ') + p.name + ' 的上游 API 密钥'} aria-pressed={keyVisibleNow ? 'true' : 'false'}
                title={keyVisibleNow ? '隐藏密钥' : '显示密钥'} onclick={(ev) => toggleProviderKey(ev, p)}>
                <Icon name={keyVisibleNow ? 'eyeOff' : 'eye'} size={15} />
              </button>
            {/if}
          </div>
          <button class="btn btn-small" onclick={(ev) => saveProviderKey(ev, p)}>保存密钥</button>
        </div>
      {/if}

      {#if infos}
        <div class="endpoint-panel">
          <div class="endpoint-item"><span class="endpoint-label">统一 BASE URL</span><span class="endpoint-value">{p.endpoint.baseUrl || ''}</span></div>
          <div class="endpoint-item"><span class="endpoint-label">支持协议</span><span class="endpoint-value plain">{infos.protos}</span></div>
          <div class="endpoint-item"><span class="endpoint-label">模型列表 URL</span><span class="endpoint-value">{infos.modelUrl}</span></div>
          <div class="endpoint-item"><span class="endpoint-label">额度 URL</span><span class="endpoint-value">{p.endpoint.quotaUrl ? p.endpoint.quotaUrl : '未配置'}</span></div>
          <div class="endpoint-item"><span class="endpoint-label">额度解析</span><span class="endpoint-value plain">{infos.quota}</span></div>
          {#if infos.overrides}<div class="endpoint-item endpoint-item-wide"><span class="endpoint-label">协议 BASE URL 覆盖</span><span class="endpoint-value">{infos.overrides}</span></div>{/if}
        </div>
      {/if}

      {#if p.catalogErr}
        <div class="notice notice-error" role="alert"><Icon name="alert" size={15} /><div><span class="notice-title">目录刷新失败</span>{p.catalogErr}</div></div>
      {/if}
      {#if ui.credText[p.name]}
        <div class="notice notice-info" role="status"><Icon name="info" size={15} /><div>{ui.credText[p.name]}</div></div>
      {/if}

      <div class="model-section">
        {#if models.length}
          <div class="model-list">
            {#each models as m (m.id)}
              {@const direct = formatLabels(m.formats)}
              <div class="model-row" class:is-enabled={m.enabled} class:disabled={!m.enabled}>
                <input type="checkbox" class="row-check" checked={m.enabled} aria-label={'启用模型 ' + m.publicId}
                  onchange={(ev) => call(() => window.go.main.App.SetModelEnabled(p.name, m.id, ev.currentTarget.checked))} />
                <div class="m-main">
                  <div class="m-id" title={m.publicId || (p.name + '/' + m.id)}><span class="m-model-name">{publicId(p, m)}</span></div>
                  <div class="m-meta">
                    <span class="meta-item">上下文 <b>{fmtCtx(m.contextWindow)}</b></span>
                    <span class="meta-item">最大输出 <b>{fmtCtx(m.maxTokens)}</b></span>
                    {#if (m.input || []).includes('image')}<span class="chip">图片输入</span>{/if}
                    {#if m.reasoning}<span class="chip chip-accent">思考</span>{/if}
                    {#if direct.length}<span class="chip chip-info" title={'直通协议: ' + direct.join(' · ')}>直通 {direct.length} 协议</span>{/if}
                  </div>
                </div>
                <div class="m-actions">
                  <button class="btn btn-small btn-ghost" aria-label={'复制模型名 ' + m.publicId} title="复制模型名" onclick={(ev) => copyText(m.publicId, ev.currentTarget)}><Icon name="copy" size={13} /><span>复制</span></button>
                </div>
              </div>
            {/each}
          </div>
        {:else}
          <div class="empty">
            <div class="empty-icon"><Icon name="layers" size={18} /></div>
            <div class="empty-title">
              {#if noModels}该渠道暂无模型
              {:else if query && ui.onlyEnabled}没有同时匹配且已启用的模型
              {:else if query}没有匹配的模型
              {:else}该渠道还没有已启用的模型{/if}
            </div>
            <div class="empty-sub">
              {#if noModels}可以点击上方「刷新目录」，或检查端点配置后重试。
              {:else if query && ui.onlyEnabled}当前搜索 “{query}” 并开启了「只显示已启用」。
              {:else if query}没有找到与 “{query}” 匹配的模型。
              {:else}关闭「只显示已启用」后可勾选要启用的模型，或点击上方「全部启用」。{/if}
            </div>
            <div class="empty-actions">
              {#if query}<button class="btn btn-small" onclick={clearProviderSearch}>清除搜索</button>{/if}
              {#if ui.onlyEnabled}<button class="btn btn-small" onclick={() => { ui.onlyEnabled = false; ui.modelLimit = MODEL_PAGE_SIZE; }}>显示全部模型</button>{/if}
              {#if !query && ui.onlyEnabled}<button class="btn btn-small btn-primary" onclick={() => call(() => window.go.main.App.SetAllModelsEnabled(p.name, true))}>全部启用</button>{/if}
            </div>
          </div>
        {/if}
        {#if remaining > 0}
          <div class="load-more"><button class="btn" onclick={() => ui.modelLimit += MODEL_PAGE_SIZE}>显示更多（还有 {remaining} 个）</button></div>
        {/if}
      </div>
    </section>
  {:else}
    <div class="empty empty-card">
      <div class="empty-icon"><Icon name="layers" size={18} /></div>
      <div class="empty-title">没有可用的渠道</div>
      <div class="empty-sub">点击左侧「添加自定义端点」接入一个 API 端点。</div>
    </div>
  {/if}
</div>
