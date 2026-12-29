<script>
  import { ui, refresh, call, enabledCountOf, providerSearchMatches, providerVisibleModels, clearProviderSearch, copyText, confirmDialog, showError, openPresetDialog, openCustomEndpointDialog, addBuiltinPreset, MODEL_PAGE_SIZE } from './store.svelte.js';
  import { fmtCtx, providerTypeLabel } from './utils.js';
  import Icon from './Icon.svelte';
  import BrandMark from './BrandMark.svelte';
  import PageHeader from './PageHeader.svelte';
  import SecretToggle from './SecretToggle.svelte';

  let editingKeyFor = $state('');

  let activeIndex = $derived((ui.state?.providers || []).findIndex((p) => p.name === ui.activeProvider));
  let p = $derived((ui.state?.providers || [])[activeIndex] || null);
  let all = $derived(p ? (p.models || []) : []);
  let enabled = $derived(enabledCountOf(p));
  let noModels = $derived(all.length === 0);
  let allEnabled = $derived(noModels || enabled === all.length);
  let noneEnabled = $derived(noModels || enabled === 0);
  let typeLabel = $derived(p ? providerTypeLabel(p) : '');
  let showKeyRow = $derived(Boolean(p && !p.isWorkBuddy && ((p.keyEnvs && p.keyEnvs.length) || p.type === 'custom' || p.apiKeySet)));
  let keyText = $derived(!p?.apiKeySet ? '未配置' : (p.apiKeyFromEnv ? '已配置 · 环境变量' : '已配置'));
  let keyVisibleNow = $derived(Boolean(p && ui.keyVisible[p.name]));
  let hasKeyDraft = $derived(Boolean(p && Object.prototype.hasOwnProperty.call(ui.providerKeys, p.name)));
  let isKeyEditing = $derived(Boolean(p && editingKeyFor === p.name));
  let infos = $derived(p ? endpointInfo(p) : null);
  let query = $derived(p ? (ui.providerSearchText[p.name] || '').trim() : '');
  let models = $derived(p ? providerVisibleModels(p).slice(0, ui.modelLimit) : []);
  let remaining = $derived(p ? providerVisibleModels(p).length - models.length : 0);
  let matchesCount = $derived(p ? providerSearchMatches(p).length : 0);
  let visibleCount = $derived(p ? providerVisibleModels(p).length : 0);
  let keyToggleAllowed = $derived(Boolean(p && (keyVisibleNow || hasKeyDraft || (ui.providerKeys[p.name] || '') || (p.apiKeySet && !hasKeyDraft))));

  let toolbarStats = $derived.by(() => {
    if (!p) return null;
    const ms = providerSearchMatches(p);
    return {
      matches: ms,
      allMatchedEnabled: ms.length > 0 && ms.every((m) => m.enabled)
    };
  });

  $effect(() => {
    const name = p?.name || '';
    editingKeyFor = '';
  });

  let recommendedPresets = $derived.by(() => {
    const presets = (ui.state?.presets || []).filter((x) => !x.added);
    const prio = ['deepseek', 'opencode-go', 'openrouter', 'anthropic', 'openai'];
    return [...presets].sort((a, b) => {
      const ia = prio.indexOf(a.name), ib = prio.indexOf(b.name);
      return (ia < 0 ? 99 : ia) - (ib < 0 ? 99 : ib);
    }).slice(0, 3);
  });

  async function toggleProviderKey(p) {
    if (ui.keyVisible[p.name] || !p.apiKeySet || hasProviderKeyDraft(p)) {
      ui.keyVisible[p.name] = !ui.keyVisible[p.name];
      return;
    }
    const key = p.name + ':loadKey';
    ui.busy[key] = true;
    try {
      ui.providerKeys[p.name] = await window.go.main.App.GetProviderAPIKey(p.name);
      ui.keyVisible[p.name] = true;
    } catch (e) { ui.credText[p.name] = '读取上游密钥失败: ' + (e?.message || e); }
    finally { delete ui.busy[key]; }
  }
  function hasProviderKeyDraft(provider) {
    return Object.prototype.hasOwnProperty.call(ui.providerKeys, provider.name);
  }
  function startEditKey(provider) {
    editingKeyFor = provider.name;
    if (!Object.prototype.hasOwnProperty.call(ui.providerKeys, provider.name)) {
      ui.providerKeys[provider.name] = '';
    }
  }
  function cancelEditKey(provider) {
    delete ui.providerKeys[provider.name];
    delete ui.keyVisible[provider.name];
    editingKeyFor = '';
  }
  async function saveProviderKey(p) {
    const key = p.name + ':saveKey';
    ui.busy[key] = true;
    try {
      const value = (ui.providerKeys[p.name] || '').trim();
      await window.go.main.App.SetProviderAPIKey(p.name, value);
      delete ui.providerKeys[p.name];
      delete ui.keyVisible[p.name];
      await refresh();
      const updated = (ui.state?.providers || []).find((x) => x.name === p.name);
      ui.credText[p.name] = value ? '上游密钥已保存'
        : updated?.apiKeyFromEnv ? '已清除配置中的上游密钥，当前仍使用环境变量 ' + updated.apiKeyFromEnv
        : updated?.apiKeySet ? '上游密钥已保存' : '上游密钥已清除';
      editingKeyFor = '';
    } catch (e) { ui.credText[p.name] = '保存密钥失败: ' + (e?.message || e); }
    finally { delete ui.busy[key]; }
  }
  async function refreshCatalog(p) {
    const key = p.name + ':refreshCatalog';
    ui.busy[key] = true;
    try {
      const n = await window.go.main.App.RefreshCatalog(p.name);
      ui.credText[p.name] = '模型列表已刷新' + (typeof n === 'number' ? '（' + n + ' 个模型）' : '');
    } catch (e) { ui.credText[p.name] = '刷新失败: ' + (e?.message || e); }
    finally { delete ui.busy[key]; }
    await refresh();
  }
  async function checkCred(p) {
    const key = p.name + ':checkCred';
    ui.busy[key] = true;
    try { ui.credText[p.name] = '登录状态正常：' + await window.go.main.App.CheckCredential(p.name); }
    catch (e) { ui.credText[p.name] = '登录态异常（请在 WorkBuddy 桌面 App 中检查登录）：' + (e?.message || e); }
    finally { delete ui.busy[key]; }
  }
  async function deleteEndpoint(p) {
    if (!(await confirmDialog('删除渠道 ' + p.name + '？其模型与配置一并移除，可在「添加渠道」重新添加。', { title: '删除渠道', confirmLabel: '删除', danger: true }))) return;
    try { await window.go.main.App.DeleteCustomEndpoint(p.name); }
    catch (e) { await showError('删除失败', e); return; }
    if (ui.activeProvider === p.name) ui.activeProvider = '';
    delete ui.providerSearchText[p.name];
    delete ui.providerKeys[p.name];
    delete ui.keyVisible[p.name];
    delete ui.credText[p.name];
    await refresh();
  }
  async function enableFiltered(provider, only) {
    const matches = providerSearchMatches(provider);
    if (!matches.length) return;
    const modelsAll = provider.models || [];
    let ids;
    if (only) {
      const otherCount = modelsAll.length - matches.length;
      if (otherCount > 0 && !(await confirmDialog('将在 ' + provider.name + ' 中只启用当前搜索匹配的 ' + matches.length + ' 个模型，并停用其余 ' + otherCount + ' 个模型。继续？', { title: '只启用匹配结果', confirmLabel: '继续' }))) return;
      ids = matches.map((m) => m.id);
    } else {
      ids = modelsAll.filter((m) => m.enabled || matches.some((x) => x.id === m.id)).map((m) => m.id);
    }
    try {
      await window.go.main.App.SetEnabledModels(provider.name, ids);
      ui.credText[provider.name] = only ? '已只启用 ' + matches.length + ' 个匹配模型' : '已启用 ' + matches.length + ' 个匹配模型';
    } catch (e) { ui.credText[provider.name] = '启用失败: ' + (e?.message || e); }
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
  function bareId(p, m) {
    const prefix = p.name + '/';
    const id = String(m.publicId || (prefix + m.id));
    return id.startsWith(prefix) ? id.slice(prefix.length) : id;
  }
  function routeId(p, m) {
    return m.publicId || (p.name + '/' + m.id);
  }
  function openAliasDialog(p, m) {
    ui.aliasEditing = { provider: p.name, publicId: m.publicId, id: m.id, price: m.price || '' };
    ui.aliasValue = m.displayAlias || '';
    ui.aliasError = '';
    ui.aliasDialogOpen = true;
  }
  function formatLabels(formats) {
    const labels = { openai: 'OpenAI', anthropic: 'Anthropic', responses: 'Responses' };
    return (formats || []).map((f) => labels[f] || f);
  }
  function endpointInfo(provider) {
    const ep = provider.endpoint;
    if (!ep) return null;
    const labels = { openai: 'OpenAI', anthropic: 'Anthropic', responses: 'Responses' };
    const protos = (ep.protocols || []).map((x) => labels[x] || x).join(' · ') || '—';
    const overrides = Object.entries(ep.protocolUrls || {}).map(([x, u]) => (labels[x] || x) + '：' + u).join('；');
    return { protos, overrides };
  }
</script>

{#if p}
  <PageHeader title={p.label || p.name} subtitle={`${p.name} · 已启用 ${enabled} / ${all.length} 个模型`}>
    <label class="switch" title="启用或停用整个渠道">
      <input type="checkbox" checked={p.enabled} aria-label={'启用渠道 ' + p.name}
        onchange={(ev) => call(() => window.go.main.App.SetProviderEnabled(p.name, ev.currentTarget.checked))} />
      <span class="switch-track" aria-hidden="true"></span>
      <span class="switch-text">渠道启用</span>
    </label>
    <button type="button" class="btn" disabled={Boolean(ui.busy[p.name + ':refreshCatalog'])} onclick={() => refreshCatalog(p)}>
      <Icon name="refresh" size={14} />{ui.busy[p.name + ':refreshCatalog'] ? '刷新中…' : '刷新模型列表'}
    </button>
    {#if p.isWorkBuddy}
      <button type="button" class="btn" disabled={Boolean(ui.busy[p.name + ':checkCred'])} onclick={() => checkCred(p)}>
        <Icon name="key" size={14} />{ui.busy[p.name + ':checkCred'] ? '检查中…' : '检查登录'}
      </button>
    {/if}
    {#if p.endpoint || p.type === 'custom'}
      <button type="button" class="btn" onclick={() => openEndpointDialog(p)}><Icon name="edit" size={14} />编辑端点</button>
    {/if}
    <button type="button" class="btn btn-ghost text-danger" aria-label={'删除渠道 ' + p.name} title="删除渠道" onclick={() => deleteEndpoint(p)}>
      <Icon name="trash" size={15} />
    </button>
  </PageHeader>

  <div class="provider-stack">
    <section class="card provider-summary-card" aria-label="连接与凭据">
      <div class="summary-row">
        <div class="summary-cell">
          <span class="summary-label">{p.isWorkBuddy ? '认证方式' : '上游 API 密钥'}</span>
          {#if p.isWorkBuddy}
            <span class="summary-value">本机桌面 App 登录态</span>
          {:else if showKeyRow}
            <span class={"chip " + (p.apiKeySet ? 'chip-success' : 'chip-muted')}>{keyText}</span>
            {#each (p.keyEnvs || []).slice(0, 1) as env}<code class="env-hint">{env}</code>{/each}
            {#if !isKeyEditing}
              <button type="button" class="btn btn-small" onclick={() => startEditKey(p)}>{p.apiKeySet ? '修改密钥' : '设置密钥'}</button>
            {/if}
          {:else}
            <span class="chip chip-muted">无需密钥</span>
          {/if}
        </div>
        {#if p.isWorkBuddy}
          <div class="summary-cell summary-endpoint">
            <span class="summary-label">上游协议</span>
            <span class="summary-value">OpenAI Chat · 跨协议自动转换</span>
          </div>
        {:else if infos}
          <div class="summary-cell summary-endpoint">
            <span class="summary-label">服务地址</span>
            <code class="endpoint-url" title={p.endpoint.baseUrl}>{p.endpoint.baseUrl || '—'}</code>
            <span class="endpoint-protos">· {infos.protos}</span>
          </div>
        {/if}
      </div>

      {#if isKeyEditing && !p.isWorkBuddy}
        <div class="key-edit-row">
          <div class={"key-input-wrap" + (keyToggleAllowed ? " has-toggle" : "")}>
            <input aria-label={'上游 API 密钥 ' + p.name} type={keyVisibleNow ? 'text' : 'password'}
              value={ui.providerKeys[p.name] || ''}
              oninput={(ev) => ui.providerKeys[p.name] = ev.currentTarget.value}
              placeholder={p.apiKeySet ? '输入新 Key 替换（留空保存可清除配置密钥）' : '输入 API Key（无鉴权端点可留空）'}
              autocomplete="off" spellcheck="false" />
            {#if keyToggleAllowed}
              <SecretToggle visible={keyVisibleNow} label={p.name + ' 的上游 API 密钥'}
                disabled={Boolean(ui.busy[p.name + ':loadKey'])} onclick={() => toggleProviderKey(p)} />
            {/if}
          </div>
          <button type="button" class="btn btn-primary" disabled={Boolean(ui.busy[p.name + ':saveKey'])} onclick={() => saveProviderKey(p)}>{ui.busy[p.name + ':saveKey'] ? '保存中…' : '保存'}</button>
          <button type="button" class="btn btn-ghost" onclick={() => cancelEditKey(p)}>取消</button>
        </div>
      {/if}

      {#if infos?.overrides}
        <details class="endpoint-details">
          <summary>各协议独立接口地址</summary>
          <div class="endpoint-overrides">{infos.overrides}</div>
        </details>
      {/if}

      {#if p.catalogErr}
        <div class="notice notice-error" role="alert"><Icon name="alert" size={14} /><div><strong>模型目录刷新失败：</strong>{p.catalogErr}</div></div>
      {/if}
      {#if ui.credText[p.name]}
        <div class="notice notice-info" role="status"><Icon name="checkCircle" size={14} /><span>{ui.credText[p.name]}</span></div>
      {/if}
    </section>

    <section class="card model-panel" aria-label={p.name + ' 模型列表'}>
      <div class="model-toolbar">
        <label class="search-field" for="searchInput">
          <span class="search-icon" aria-hidden="true"><Icon name="search" size={15} /></span>
          <input id="searchInput" type="text" placeholder={'搜索 ' + p.name + ' 的模型…'}
            spellcheck="false" autocomplete="off"
            bind:value={ui.searchText}
            oninput={() => { if (p) ui.providerSearchText[p.name] = ui.searchText; ui.modelLimit = MODEL_PAGE_SIZE; }}
            onkeydown={(ev) => { if (ev.key === 'Escape' && ui.searchText) clearProviderSearch(); }} />
          {#if ui.searchText}
            <button id="btnClearSearch" type="button" class="search-clear" aria-label="清除搜索" title="清除搜索" onclick={(ev) => { ev.preventDefault(); clearProviderSearch(); }}>
              <Icon name="x" size={13} />
            </button>
          {/if}
        </label>
        <label class="filter-toggle" title="只显示当前渠道已启用的模型">
          <input id="enabledOnlyToggle" type="checkbox" bind:checked={ui.onlyEnabled} onchange={() => {
            try { localStorage.setItem('providerGateway.onlyEnabled', ui.onlyEnabled ? '1' : '0'); } catch {}
            ui.modelLimit = MODEL_PAGE_SIZE;
          }} />
          <span class="switch-track" aria-hidden="true"></span>
          <span class="filter-toggle-text">只显示已启用</span>
        </label>
        <div class="toolbar-actions">
          {#if query && toolbarStats?.matches.length}
            <button type="button" class="btn" disabled={toolbarStats.allMatchedEnabled} onclick={() => enableFiltered(p, false)}>启用匹配结果</button>
            <button type="button" class="btn" onclick={() => enableFiltered(p, true)}>只启用匹配结果</button>
          {:else if !query}
            <button type="button" class="btn" disabled={allEnabled} onclick={() => call(() => window.go.main.App.SetAllModelsEnabled(p.name, true))}>全部启用</button>
            <button type="button" class="btn" disabled={noneEnabled} onclick={() => call(() => window.go.main.App.SetAllModelsEnabled(p.name, false))}>全部停用</button>
          {/if}
        </div>
        <span id="modelSummaryText" class="summary-text" aria-live="polite">
          {#if query || ui.onlyEnabled}匹配 <b>{visibleCount}</b> / {matchesCount || all.length}{:else}共 {all.length} 个{/if}
        </span>
      </div>

      {#if models.length}
        <div class="model-list">
          {#each models as m (m.id)}
            <div class={"model-row" + (m.enabled ? " is-enabled" : " disabled")}>
              <input type="checkbox" class="row-check" checked={m.enabled} aria-label={'启用模型 ' + m.publicId}
                onchange={(ev) => call(() => window.go.main.App.SetModelEnabled(p.name, m.id, ev.currentTarget.checked))} />
              <div class="m-main">
                <div class="m-id" title={'模型 ID：' + routeId(p, m)}>
                  <span class="m-model-name">{bareId(p, m)}</span>
                  {#if m.price}<span class={"chip-price" + (m.price === '免费' ? ' is-free' : '')}>{m.price}</span>{/if}
                  {#if m.displayAlias}<span class="m-alias-text">{m.displayAlias}</span>{/if}
                </div>
                <div class="m-meta">
                  <span>上下文 {fmtCtx(m.contextWindow)}</span>
                  <span>输出 {fmtCtx(m.maxTokens)}</span>
                  {#if (m.input || []).includes('image')}<span>图像输入</span>{/if}
                  {#if m.reasoning}<span>推理</span>{/if}
                  {#if (m.formats || []).length}
                    <span class="m-formats" title={'直通协议：' + formatLabels(m.formats).join(' · ')}>直通 {formatLabels(m.formats).join('·')}</span>
                  {/if}
                </div>
              </div>
              <div class="m-actions">
                <button type="button" class="btn btn-ghost btn-small" aria-label={'设置模型别名 ' + m.publicId} title="设置展示别名（不影响路由 ID）" onclick={() => openAliasDialog(p, m)}><Icon name="edit" size={12} />别名</button>
                <button type="button" class="btn btn-ghost btn-small" aria-label={'复制可路由模型 ID ' + routeId(p, m)} title={'复制模型 ID：' + routeId(p, m)} onclick={() => copyText(routeId(p, m), 'model:' + p.name + ':' + m.id)}><Icon name="copy" size={12} />{ui.copied['model:' + p.name + ':' + m.id] ? '已复制' : '复制 ID'}</button>
              </div>
            </div>
          {/each}
        </div>
      {:else}
        <div class="empty">
          <div class="empty-title">
            {#if noModels}该渠道暂无模型
            {:else if query && ui.onlyEnabled}没有同时匹配且已启用的模型
            {:else if query}没有匹配的模型
            {:else}该渠道还没有已启用的模型{/if}
          </div>
          <div class="empty-sub">
            {#if noModels}可以点击上方「刷新模型列表」，或检查端点配置后重试。
            {:else if query && ui.onlyEnabled}当前搜索 “{query}” 并开启了「只显示已启用」。
            {:else if query}没有找到与 “{query}” 匹配的模型。
            {:else}关闭「只显示已启用」后可勾选要启用的模型，或点击「全部启用」。{/if}
          </div>
          <div class="empty-actions">
            {#if query}<button type="button" class="btn btn-small" onclick={clearProviderSearch}>清除搜索</button>{/if}
            {#if ui.onlyEnabled}<button type="button" class="btn btn-small" onclick={() => { ui.onlyEnabled = false; ui.modelLimit = MODEL_PAGE_SIZE; }}>显示全部模型</button>{/if}
            {#if !query && ui.onlyEnabled}<button type="button" class="btn btn-small btn-primary" onclick={() => call(() => window.go.main.App.SetAllModelsEnabled(p.name, true))}>全部启用</button>{/if}
          </div>
        </div>
      {/if}
      {#if remaining > 0}
        <div class="load-more"><button type="button" class="btn btn-small" onclick={() => ui.modelLimit += MODEL_PAGE_SIZE}>显示更多（还有 {remaining} 个）</button></div>
      {/if}
    </section>
  </div>
{:else}
  <div class="onboarding-wrap">
    <div class="card onboarding-card">
      <div class="onboarding-logo" aria-hidden="true"><BrandMark size={28} /></div>
      <h2>接入你的第一个模型渠道</h2>
      <p>选择内置服务商预设一键接入，或手动添加兼容 OpenAI、Anthropic、Responses 协议的 API 端点。配置统一保存在本机。</p>
      <div class="onboarding-actions">
        <button id="btnOnboardingAdd" type="button" class="btn btn-primary" onclick={() => openPresetDialog()}><Icon name="plus" size={15} />添加渠道</button>
        <button type="button" class="btn" onclick={openCustomEndpointDialog}>自定义 API 端点</button>
      </div>
      {#if recommendedPresets.length}
        <div class="onboarding-presets">
          <div class="onboarding-presets-label">常用预设快速开始</div>
          <div class="quick-presets">
            {#each recommendedPresets as preset (preset.name)}
              <button type="button" class="btn btn-small" disabled={Boolean(ui.presetAddingName)} onclick={() => addBuiltinPreset(preset.name)}>
                {preset.label || preset.name}{ui.presetAddingName === preset.name ? '（添加中…）' : ''}
              </button>
            {/each}
          </div>
        </div>
      {/if}
    </div>
  </div>
{/if}
