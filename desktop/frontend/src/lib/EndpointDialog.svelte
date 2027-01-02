<script>
  import { tick, untrack } from 'svelte';

  import { ui, refresh, selectProvider, confirmDialog } from './store.svelte.js';
  import Icon from './Icon.svelte';
  import KeyField from './KeyField.svelte';

  // 与后端 customEndpointNameRE 保持一致：大小写字母、数字、点、下划线、连字符，首字符为字母或数字。
  const NAME_RE = /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/;
  const PROTOCOLS = [
    ['openai', 'OpenAI Chat', 'POST …/chat/completions', 'https://api.example.com/v1'],
    ['anthropic', 'Anthropic Messages', 'POST …/v1/messages', 'https://api.example.com/anthropic'],
    ['responses', 'OpenAI Responses', 'POST …/responses', 'https://api.example.com/v1']
  ];
  // 额度查询的鉴权头写法。第一项必须存空串：留空 = 跟随内置预设，
  // 存成 "bearer" 会覆盖预设里的裸 key 写法（智谱开放平台监控接口就是裸 key）。
  const QUOTA_AUTH_OPTIONS = [
    ['', '默认', '跟随内置预设 / Bearer 令牌'],
    ['bearer', 'Bearer 令牌', 'Authorization: Bearer 密钥'],
    ['raw', '裸密钥', 'Authorization: 密钥'],
    ['auto', '自动回退', '先 Bearer，鉴权失败再试裸密钥']
  ];

  let dialogEl;
  let advancedOpen = $state(false);
  let endpointKeyVisible = $state(false);
  let endpointKeyEditing = $state(false);
  let nameTouched = $state(false);
  let wasOpen = false;

  $effect(() => {
    if (!ui.endpointDialogOpen) {
      wasOpen = false;
      advancedOpen = false;
      endpointKeyVisible = false;
      endpointKeyEditing = false;
      nameTouched = false;
      // 关闭后不留明文密钥在内存里。
      ui.endpointKeyDirty = false;
      ui.endpointForm.apiKey = '';
      return;
    }
    if (wasOpen) return;
    wasOpen = true;
    // 只在打开时按已有内容决定是否展开；之后不再跟随表单变化，避免用户折叠后又被弹开。
    advancedOpen = untrack(() => {
      const f = ui.endpointForm;
      return Boolean(
        (f.modelsUrl || '').trim() || (f.quotaUrl || '').trim() || (f.quotaFormat || '').trim() ||
        (f.quotaAuth || '').trim() ||
        Object.values(f.protocolUrls || {}).some((v) => (v || '').trim())
      );
    });
  });

  $effect(() => {
    if (!dialogEl) return;
    if (ui.endpointDialogOpen && !dialogEl.open) {
      dialogEl.showModal();
      tick().then(() => {
        // 编辑态渠道名称是禁用的，焦点落在禁用元素上等于没聚焦：退到地址栏。
        const nameEl = document.getElementById('epName');
        const target = nameEl && !nameEl.disabled ? nameEl : document.getElementById('epBaseUrl');
        target?.focus();
      });
    } else if (!ui.endpointDialogOpen && dialogEl.open) dialogEl.close();
  });

  let nameError = $derived.by(() => {
    if (ui.endpointEditingName) return '';
    const value = (ui.endpointForm.name || '').trim();
    if (!value || !NAME_RE.test(value)) return value ? '只能用字母（大小写均可）、数字、点、下划线和连字符，并以字母或数字开头' : '';
    if ((ui.state?.providers || []).some((p) => p.name === value)) return '渠道名称「' + value + '」已存在';
    return '';
  });
  let showNameError = $derived(Boolean(nameTouched && nameError));
  let selectedProtocols = $derived(PROTOCOLS.filter(([proto]) => ui.endpointForm.protocols.includes(proto)));

  function toggleProtocol(proto, checked) {
    const current = ui.endpointForm.protocols || [];
    ui.endpointForm.protocols = checked ? [...current, proto] : current.filter((p) => p !== proto);
  }
  function setProtocolUrl(proto, value) {
    ui.endpointForm.protocolUrls = { ...ui.endpointForm.protocolUrls, [proto]: value };
  }
  function protocolUrlId(proto) {
    return 'epUrl' + proto.charAt(0).toUpperCase() + proto.slice(1);
  }
  function showEndpointError(message) {
    ui.endpointError = message;
    tick().then(() => document.getElementById('epError')?.scrollIntoView({ block: 'nearest' }));
  }
  function saveErrorText(e) {
    const raw = String(e?.message || e || '');
    const dup = raw.match(/^provider "(.+)" already exists$/);
    if (dup) return '渠道名称「' + dup[1] + '」已存在';
    if (raw.startsWith('invalid provider name')) return '渠道名称不合法：只能用字母（大小写均可）、数字、点、下划线和连字符，并以字母或数字开头';
    return '保存失败: ' + raw;
  }
  function parseQuotaFormat(raw) {
    const text = String(raw || '').trim();
    if (!text) return null;
    let parsed;
    try { parsed = JSON.parse(text); }
    catch (e) { throw new Error('额度解析格式不是合法 JSON：' + (e?.message || e)); }
    if (parsed === null) return null;
    if (Array.isArray(parsed) || typeof parsed !== 'object') throw new Error('额度解析格式必须是一个 JSON 对象');
    return parsed;
  }
  async function submit() {
    const f = ui.endpointForm;
    nameTouched = true;
    if (!f.name.trim()) return showEndpointError('请填写渠道名称');
    if (nameError) return showEndpointError(nameError);
    if (!f.protocols.length) return showEndpointError('至少选择一种支持协议');
    if (!f.baseUrl.trim()) return showEndpointError('请填写统一 Base URL');
    let quotaFormat;
    try { quotaFormat = parseQuotaFormat(f.quotaFormat); }
    catch (e) { advancedOpen = true; return showEndpointError(e.message); }
    const input = {
      baseUrl: f.baseUrl.trim(),
      protocols: f.protocols,
      protocolUrls: Object.fromEntries(Object.entries(f.protocolUrls || {}).filter(([, v]) => v && v.trim()).map(([k, v]) => [k, v.trim()])),
      modelsUrl: f.modelsUrl.trim(),
      quotaUrl: f.quotaUrl.trim(),
      quotaAuth: f.quotaAuth || '',
      quotaFormat
    };
    if (!ui.endpointEditingName) {
      input.apiKey = f.apiKey.trim();
    } else if (ui.endpointKeyDirty) {
      // 编辑态：只有用户动过密钥才提交；留空不会静默清掉已保存的密钥。
      const value = f.apiKey.trim();
      if (!value) return showEndpointError('新密钥不能为空；如需移除已保存的密钥请点击「清除密钥」');
      input.apiKey = value;
    }
    ui.endpointError = '';
    ui.busy.endpointSave = true;
    try {
      if (ui.endpointEditingName) await window.go.main.App.UpdateCustomEndpoint(ui.endpointEditingName, input);
      else await window.go.main.App.AddCustomEndpoint(f.name.trim(), input);
      const name = ui.endpointEditingName || f.name.trim();
      ui.endpointDialogOpen = false;
      await refresh();
      // 新渠道要等状态刷新后才存在，先刷新再选中。
      selectProvider(name);
    } catch (e) {
      showEndpointError(saveErrorText(e));
    } finally {
      delete ui.busy.endpointSave;
    }
  }
  let endpointKeyMode = $derived(ui.endpointForm.apiKeySet && !endpointKeyEditing ? 'masked' : 'edit');

  // 眼睛：隐藏 → 显示（此时才取明文）；显示 → 隐藏。
  async function toggleEndpointKey() {
    if (endpointKeyVisible) {
      endpointKeyVisible = false;
      // 只读展示态才丢弃明文；输入框里的内容要保留。
      if (endpointKeyMode === 'masked') ui.endpointForm.apiKey = '';
      return;
    }
    if (!ui.endpointForm.apiKey && ui.endpointEditingName) {
      try {
        const value = await window.go.main.App.GetProviderAPIKey(ui.endpointEditingName);
        ui.endpointForm.apiKey = value || '';
      } catch (e) { return showEndpointError('读取密钥失败：' + (e?.message || e)); }
    }
    endpointKeyVisible = true;
  }

  // 进入编辑态：预填真实密钥；读取失败时保持未改动状态，保存不会动到原密钥。
  async function startEndpointKeyEdit() {
    endpointKeyEditing = true;
    endpointKeyVisible = false;
    ui.endpointKeyDirty = false;
    try {
      const value = await window.go.main.App.GetProviderAPIKey(ui.endpointEditingName);
      ui.endpointForm.apiKey = value || '';
      if (!value) showEndpointError('未读取到密钥，保存时不会改动当前密钥');
    } catch (e) {
      ui.endpointForm.apiKey = '';
      showEndpointError('读取密钥失败，保存时不会改动当前密钥：' + (e?.message || e));
    }
  }

  async function clearEndpointKey() {
    if (!ui.endpointEditingName) return;
    if (!(await confirmDialog('清除该端点的 API 密钥？清除后该渠道的请求将不再携带鉴权信息。', { title: '清除密钥', confirmLabel: '清除', danger: true }))) return;
    try {
      await window.go.main.App.SetProviderAPIKey(ui.endpointEditingName, '');
      ui.endpointForm.apiKey = '';
      ui.endpointForm.apiKeySet = false;
      ui.endpointKeyDirty = false;
      endpointKeyEditing = false;
      endpointKeyVisible = false;
      await refresh();
      const updated = (ui.state?.providers || []).find((p) => p.name === ui.endpointEditingName);
      ui.endpointForm.apiKeySet = Boolean(updated?.endpoint?.apiKeySet);
    } catch (e) { showEndpointError('清除密钥失败：' + (e?.message || e)); }
  }
</script>

<dialog id="endpointDialog" class="endpoint-dialog" bind:this={dialogEl} aria-labelledby="endpointDialogTitle"
  onclose={() => ui.endpointDialogOpen = false}
  onclick={(ev) => { if (ev.target === ev.currentTarget) ui.endpointDialogOpen = false; }}>
  <form id="endpointForm" class="dialog-form" onsubmit={(ev) => { ev.preventDefault(); submit(); }}>
    <div class="dialog-head">
      <div>
        <h2 id="endpointDialogTitle">{ui.endpointEditingName ? '编辑自定义 API 端点' : '添加自定义 API 端点'}</h2>
        <p class="dialog-hint">填写服务商提供的接口信息，保存后即可在网关中使用它的模型与余额。带 * 的为必填项，其余可留空。</p>
      </div>
      <button type="button" class="btn btn-ghost btn-icon" aria-label="关闭对话框" onclick={() => ui.endpointDialogOpen = false}>
        <Icon name="x" size={16} />
      </button>
    </div>
    <div class="dialog-body">
      {#if ui.endpointError}
        <div id="epError" class="form-error" role="alert">{ui.endpointError}</div>
      {/if}
      <div class="form-grid">
        <label class="form-field"><span>渠道名称 *</span>
          <input id="epName" type="text" bind:value={ui.endpointForm.name} disabled={Boolean(ui.endpointEditingName)} spellcheck="false" autocomplete="off"
            placeholder="例如 MiniMax" maxlength="64" aria-invalid={showNameError ? 'true' : undefined} aria-describedby="epNameHint"
            onblur={() => nameTouched = true} />
          <small id="epNameHint" class={showNameError ? 'field-error' : undefined}>
            {#if ui.endpointEditingName}名称创建后不可修改。
            {:else if showNameError}{nameError}
            {:else}仅限字母（大小写均可）、数字、点、下划线和连字符，并以字母或数字开头。{/if}
          </small>
        </label>
        <div class="form-field">
          <label for="epKey">{ui.endpointEditingName ? 'API 密钥' : 'API 密钥（可选）'}</label>
          <KeyField id="epKey"
            mode={endpointKeyMode}
            value={ui.endpointForm.apiKey || ''}
            set={Boolean(ui.endpointForm.apiKeySet)}
            visible={endpointKeyVisible}
            label="API 密钥"
            placeholder={ui.endpointForm.apiKeySet ? '输入新密钥替换当前密钥' : '留空 = 无鉴权'}
            oninput={(v) => { ui.endpointForm.apiKey = v; ui.endpointKeyDirty = true; }}
            ontoggle={toggleEndpointKey} />
          {#if ui.endpointForm.apiKeySet && !endpointKeyEditing}
            <div class="ep-key-actions">
              <button type="button" class="btn btn-small" onclick={startEndpointKeyEdit}>修改密钥</button>
              <button type="button" class="btn btn-small btn-ghost text-danger" onclick={clearEndpointKey}>清除密钥</button>
            </div>
            <small>密钥保存在本机。点眼睛可显示明文，「修改密钥」可替换，「清除密钥」会移除。</small>
          {:else if ui.endpointForm.apiKeySet}
            <small>留空保存不会改动当前密钥；如需移除请用「清除密钥」。</small>
          {:else}
            <small>仅保存在本机，添加后可在渠道页修改。</small>
          {/if}
        </div>
      </div>

      <div class="form-section" role="group" aria-labelledby="epProtocolTitle">
        <div class="form-section-title" id="epProtocolTitle">支持协议 *</div>
        <div class="protocol-options">
          {#each PROTOCOLS as [proto, label, hint] (proto)}
            <label class={"protocol-option" + (ui.endpointForm.protocols.includes(proto) ? " is-checked" : "")}>
              <input type="checkbox" name="epProtocol" value={proto} checked={ui.endpointForm.protocols.includes(proto)}
                onchange={(ev) => toggleProtocol(proto, ev.currentTarget.checked)} />
              <span><b>{label}</b><small>{hint}</small></span>
            </label>
          {/each}
        </div>
        <small class="form-hint">选择服务商支持的接口格式，未声明的入站协议将由网关自动转换。</small>
      </div>

      <label class="form-field"><span>统一 Base URL *</span>
        <input id="epBaseUrl" type="text" class="mono-input" bind:value={ui.endpointForm.baseUrl} spellcheck="false" autocomplete="off" placeholder="https://api.example.com/v1" />
        <small>填写服务商提供的基础地址；如各接口地址不同，可在高级设置中单独指定。</small>
      </label>

      <details class="advanced-fields" id="epAdvancedFields" bind:open={advancedOpen}>
        <summary>高级设置（独立协议地址、模型/额度接口与解析格式）</summary>
        <div class="advanced-fields-body">
          <div class="sub-section-title">各协议 Base URL（可选）</div>
            <small class="form-hint">留空时使用上方的统一 Base URL。</small>
          {#if selectedProtocols.length}
            <div class="form-grid">
              {#each selectedProtocols as [proto, label, , urlPlaceholder] (proto)}
                <label class="form-field"><span>{label} Base URL</span><input id={protocolUrlId(proto)} class="mono-input" type="text" value={(ui.endpointForm.protocolUrls || {})[proto] || ''} oninput={(ev) => setProtocolUrl(proto, ev.currentTarget.value)} spellcheck="false" autocomplete="off" placeholder={urlPlaceholder} /></label>
              {/each}
            </div>
          {:else}
            <small class="form-hint">先在上方勾选支持协议，再按需覆盖对应协议的地址。</small>
          {/if}
          <label class="form-field"><span>模型列表 URL（可选）</span>
            <input id="epModelsUrl" class="mono-input" type="text" bind:value={ui.endpointForm.modelsUrl} spellcheck="false" autocomplete="off" placeholder={'留空 = 自动尝试 {Base URL}/models'} />
            <small>服务商模型列表不在默认路径时再填写。</small>
          </label>
          <label class="form-field"><span>额度信息 URL（可选）</span>
            <input id="epQuotaUrl" class="mono-input" type="text" bind:value={ui.endpointForm.quotaUrl} spellcheck="false" autocomplete="off" placeholder="填写服务商提供的额度查询地址" />
            <small>没有额度查询接口则留空。</small>
          </label>
          <div class="form-field">
            <span>额度接口鉴权（可选）</span>
            <div class="quota-auth-options" role="radiogroup" aria-label="额度接口鉴权方式">
              {#each QUOTA_AUTH_OPTIONS as [value, label, hint] (value)}
                <label class={"protocol-option quota-auth-option" + ((ui.endpointForm.quotaAuth || '') === value ? " is-checked" : "")}>
                  <input type="radio" name="epQuotaAuth" {value} bind:group={ui.endpointForm.quotaAuth} />
                  <span><b>{label}</b><small>{hint}</small></span>
                </label>
              {/each}
            </div>
            <small>少数服务商的额度接口（如智谱开放平台监控接口）要求密钥不带 Bearer 前缀。</small>
          </div>
          <label class="form-field"><span>额度响应解析格式（可选，JSON）</span>
            <textarea id="epQuotaFormat" class="code-textarea" rows="5" bind:value={ui.endpointForm.quotaFormat} spellcheck="false" autocomplete="off" placeholder={'{ "unit": "USD", "remaining": "data.balance.remaining" }'}></textarea>
            <small>指定如何从额度接口 JSON 中取余额/用量（支持多周期限额窗口）。</small>
          </label>
          <details class="quota-examples">
            <summary>字段说明与填写示例</summary>
            <p><b>怎么写：</b>左边的键是网关统一字段，右边的值是服务商返回数据里的路径（从响应根开始，用 <code>.</code> 逐层往下，数组用 <code>[0]</code>，也支持 <code>data["a.b"]</code>、<code>$.data.balance</code>）。</p>
            <div class="quota-table-wrap">
              <table class="quota-field-table">
                <thead><tr><th>字段</th><th>作用</th><th>是否必须</th><th>没有时</th></tr></thead>
                <tbody>
                  <tr><td><code>total</code> / <code>used</code> / <code>remaining</code></td><td>总额 / 已用 / 剩余（填路径，数字或数字字符串）</td><td>三选一即可（或与 <code>unlimited</code> 四选一）</td><td>填了其中两项会自动算第三项</td></tr>
                  <tr><td><code>unlimited</code></td><td>是否无限额（填路径，布尔值或 <code>"true"</code>/<code>"false"</code>）</td><td>可选</td><td><code>true</code> 时显示「无限」</td></tr>
                  <tr><td><code>label</code> / <code>unit</code></td><td>显示名称 / 金额单位，如 USD / CNY（直接写字面文字）</td><td>可选</td><td>只显示默认名称或数字</td></tr>
                  <tr><td><code>resetsAt</code></td><td>重置时间（填路径）</td><td>可选</td><td>不显示重置时间</td></tr>
                  <tr><td><code>windows</code></td><td>多周期限额进度条数组，每项含 <code>label</code>、<code>percent</code>（已用 0–100）</td><td>与金额字段多选一</td><td>不显示多窗口进度条</td></tr>
                  <tr><td><code>values</code></td><td>额外展示字段：<code>显示名 → 路径</code>，最多 32 个</td><td>可选</td><td>不提取额外字段</td></tr>
                  <tr><td><code>compact</code></td><td>只显示剩余额度或窗口列表，设为 <code>true</code></td><td>可选</td><td>默认逐项显示金额明细</td></tr>
                </tbody>
              </table>
            </div>
            <p><b>异常：</b>路径不存在、值类型不对、响应不是 JSON，额度查询会失败并显示错误；路径值为 <code>null</code> 视为未设置。</p>
            <div class="quota-example">
              <b>示例 · 服务商返回数组里的余额字符串</b>
              <pre>响应 &#123;"data":&#123;"balance_infos":[&#123;"total_balance":"12.50"&#125;]&#125;&#125;
格式 &#123;"label":"账户余额","unit":"CNY","remaining":"data.balance_infos[0].total_balance"&#125;</pre>
            </div>
            <div class="quota-example">
              <b>示例 · 5 小时 / 每周 / 每月限额进度条</b>
              <pre>格式 &#123;"label":"套餐用量","windows":[&#123;"label":"5 小时","percent":"usage.rolling.percent","resetsAt":"usage.rolling.resetsAt"&#125;,&#123;"label":"每周","percent":"usage.weekly.percent"&#125;]&#125;</pre>
            </div>
          </details>
        </div>
      </details>
    </div>
    <div class="dialog-actions">
      <button type="button" class="btn" id="btnEndpointCancel" onclick={() => ui.endpointDialogOpen = false}>取消</button>
      <button type="submit" class="btn btn-primary" id="btnEndpointSave" disabled={Boolean(ui.busy.endpointSave)}>{ui.busy.endpointSave ? '保存中…' : ui.endpointEditingName ? '保存修改' : '添加端点'}</button>
    </div>
  </form>
</dialog>
