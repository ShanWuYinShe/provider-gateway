<script>
  import { ui, refresh, selectProvider } from './store.svelte.js';
  import Icon from './Icon.svelte';
  import SecretToggle from './SecretToggle.svelte';

  let dialogEl;
  let advancedOpen = $state(false);
  let endpointKeyVisible = $state(false);

  $effect(() => {
    if (!ui.endpointDialogOpen) {
      advancedOpen = false;
      endpointKeyVisible = false;
      return;
    }
    const f = ui.endpointForm;
    advancedOpen = Boolean(
      (f.modelsUrl || '').trim() || (f.quotaUrl || '').trim() || (f.quotaFormat || '').trim() ||
      Object.values(f.protocolUrls || {}).some((v) => (v || '').trim())
    );
  });

  $effect(() => {
    if (!dialogEl) return;
    if (ui.endpointDialogOpen && !dialogEl.open) dialogEl.showModal();
    else if (!ui.endpointDialogOpen && dialogEl.open) dialogEl.close();
  });

  function toggleProtocol(proto, checked) {
    const current = ui.endpointForm.protocols || [];
    ui.endpointForm.protocols = checked ? [...current, proto] : current.filter((p) => p !== proto);
  }
  function setProtocolUrl(proto, value) {
    ui.endpointForm.protocolUrls = { ...ui.endpointForm.protocolUrls, [proto]: value };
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
    if (!f.name.trim()) return void (ui.endpointError = '请填写渠道名称');
    if (!f.protocols.length) return void (ui.endpointError = '至少选择一种支持协议');
    if (!f.baseUrl.trim()) return void (ui.endpointError = '请填写统一 Base URL');
    let quotaFormat;
    try { quotaFormat = parseQuotaFormat(f.quotaFormat); }
    catch (e) { advancedOpen = true; return void (ui.endpointError = e.message); }
    const input = {
      baseUrl: f.baseUrl.trim(),
      protocols: f.protocols,
      protocolUrls: Object.fromEntries(Object.entries(f.protocolUrls || {}).filter(([, v]) => v && v.trim()).map(([k, v]) => [k, v.trim()])),
      modelsUrl: f.modelsUrl.trim(),
      quotaUrl: f.quotaUrl.trim(),
      quotaFormat
    };
    if (!ui.endpointEditingName) input.apiKey = f.apiKey.trim();
    ui.endpointError = '';
    ui.busy.endpointSave = true;
    try {
      if (ui.endpointEditingName) await window.go.main.App.UpdateCustomEndpoint(ui.endpointEditingName, input);
      else await window.go.main.App.AddCustomEndpoint(f.name.trim(), input);
      const name = ui.endpointEditingName || f.name.trim();
      ui.endpointDialogOpen = false;
      selectProvider(name);
      await refresh();
    } catch (e) {
      ui.endpointError = '保存失败: ' + (e?.message || e);
    } finally {
      delete ui.busy.endpointSave;
    }
  }
  let showEndpointKeyToggle = $derived(Boolean(ui.endpointForm.apiKey));
</script>

<dialog id="endpointDialog" class="endpoint-dialog" bind:this={dialogEl} aria-labelledby="endpointDialogTitle" onclose={() => ui.endpointDialogOpen = false} onclick={(ev) => { if (ev.target === ev.currentTarget) ui.endpointDialogOpen = false; }} tabindex="-1">
  <form id="endpointForm" onsubmit={(ev) => { ev.preventDefault(); submit(); }}>
    <div class="dialog-head">
      <div>
        <h2 id="endpointDialogTitle">{ui.endpointEditingName ? '编辑自定义 API 端点' : '添加自定义 API 端点'}</h2>
        <p class="dialog-hint">填写服务商提供的接口信息，保存后即可在网关中使用它的模型与余额。</p>
      </div>
      <button type="button" class="btn btn-small btn-ghost btn-icon" id="btnEndpointClose" aria-label="关闭对话框" onclick={() => ui.endpointDialogOpen = false}>
        <Icon name="x" size={16} />
      </button>
    </div>
    <div class="dialog-body">
      <div id="epError" class={"form-error" + (!ui.endpointError ? " hidden" : "")} role="alert">{ui.endpointError}</div>
      <div class="form-grid">
        <label class="form-field"><span>渠道名称 *</span>
          <input id="epName" type="text" bind:value={ui.endpointForm.name} disabled={Boolean(ui.endpointEditingName)} spellcheck="false" autocomplete="off" placeholder="例如 acme" maxlength="64" />
          <small>用于区分渠道，仅限小写字母、数字、点、下划线和连字符。</small>
        </label>
        <div class={"form-field" + (ui.endpointEditingName ? " hidden" : "")} id="epKeyRow">
          <label for="epKey">API 密钥（可选）</label>
          <div class={"key-input-wrap" + (showEndpointKeyToggle ? " has-toggle" : "")}>
            <input id="epKey" type={endpointKeyVisible ? 'text' : 'password'} bind:value={ui.endpointForm.apiKey}
              autocomplete="off" spellcheck="false" placeholder="留空 = 无鉴权" />
            {#if showEndpointKeyToggle}
              <SecretToggle visible={endpointKeyVisible} label="API 密钥"
                data-action="toggle-endpoint-key" onclick={() => endpointKeyVisible = !endpointKeyVisible} />
            {/if}
          </div>
          <small>仅保存在本机。添加后也可在渠道卡片上修改。</small>
        </div>
      </div>
      <fieldset class="form-fieldset">
        <legend>支持协议 *（可多选）</legend>
        <div class="protocol-options">
          {#each [['openai', 'OpenAI Chat', 'POST …/chat/completions'], ['anthropic', 'Anthropic Messages', 'POST …/v1/messages'], ['responses', 'OpenAI Responses', 'POST …/responses']] as [proto, label, hint]}
            <label class={"protocol-option" + (ui.endpointForm.protocols.includes(proto) ? " is-checked" : "")}>
              <input type="checkbox" name="epProtocol" value={proto} checked={ui.endpointForm.protocols.includes(proto)}
                onchange={(ev) => toggleProtocol(proto, ev.currentTarget.checked)} />
              <span><b>{label}</b><small>{hint}</small></span>
            </label>
          {/each}
        </div>
        <small class="form-hint">选择服务商支持哪些接口格式；可多选。</small>
      </fieldset>
      <label class="form-field"><span>统一 Base URL *</span>
        <input id="epBaseUrl" type="text" bind:value={ui.endpointForm.baseUrl} spellcheck="false" autocomplete="off" placeholder="https://api.example.com/v1" />
        <small>填写服务商提供的基础地址；如各接口地址不同，可在下方单独填写。</small>
      </label>
      <details class="advanced-fields" id="epAdvancedFields" bind:open={advancedOpen}>
        <summary>高级设置：各协议独立地址、模型/额度接口与解析格式</summary>
        <div class="advanced-fields-body">
          <fieldset class="form-fieldset">
            <legend>各协议 Base URL（可选，留空使用统一 Base URL）</legend>
            <div class="form-grid">
              <label class="form-field"><span>OpenAI Chat Base URL</span><input id="epUrlOpenai" type="text" value={(ui.endpointForm.protocolUrls || {}).openai || ''} oninput={(ev) => setProtocolUrl('openai', ev.currentTarget.value)} spellcheck="false" autocomplete="off" placeholder="https://api.example.com/v1" /></label>
              <label class="form-field"><span>Anthropic Messages Base URL</span><input id="epUrlAnthropic" type="text" value={(ui.endpointForm.protocolUrls || {}).anthropic || ''} oninput={(ev) => setProtocolUrl('anthropic', ev.currentTarget.value)} spellcheck="false" autocomplete="off" placeholder="https://api.example.com/anthropic" /></label>
              <label class="form-field"><span>OpenAI Responses Base URL</span><input id="epUrlResponses" type="text" value={(ui.endpointForm.protocolUrls || {}).responses || ''} oninput={(ev) => setProtocolUrl('responses', ev.currentTarget.value)} spellcheck="false" autocomplete="off" placeholder="https://api.example.com/v1" /></label>
            </div>
            <small class="form-hint">未填写的协议自动使用上方「统一 Base URL」。</small>
          </fieldset>
          <label class="form-field"><span>模型列表 URL（可选）</span>
            <input id="epModelsUrl" type="text" bind:value={ui.endpointForm.modelsUrl} spellcheck="false" autocomplete="off" placeholder={'留空 = 自动尝试 {Base URL}/models'} />
            <small>服务商模型列表不在默认路径时再填写。</small>
          </label>
          <label class="form-field"><span>额度信息 URL（可选）</span>
            <input id="epQuotaUrl" type="text" bind:value={ui.endpointForm.quotaUrl} spellcheck="false" autocomplete="off" placeholder="填写服务商提供的额度查询地址" />
            <small>没有额度查询接口则留空。</small>
          </label>
          <label class="form-field"><span>额度响应解析格式（可选，JSON）</span>
            <textarea id="epQuotaFormat" class="code-textarea" rows="5" bind:value={ui.endpointForm.quotaFormat} spellcheck="false" autocomplete="off" placeholder={'{ "unit": "USD", "remaining": "data.balance.remaining" }'}></textarea>
            <small>指定如何从额度接口 JSON 中取余额/用量（支持多周期限额窗口）；规则与示例见下方「字段说明」。</small>
          </label>
          <details class="quota-examples">
            <summary>字段说明（是否必填 / 缺失后果）+ 填写示例</summary>
            <p><b>怎么写：</b>左边的键是网关统一字段，右边的值是服务商返回数据里的路径（从响应根开始，用 <code>.</code> 逐层往下，数组用 <code>[0]</code>，也支持 <code>data["a.b"]</code>、<code>$.data.balance</code>）。</p>
            <table class="quota-field-table">
              <thead><tr><th>字段</th><th>作用</th><th>是否必须</th><th>没有时</th></tr></thead>
              <tbody>
                <tr><td><code>total</code> / <code>used</code> / <code>remaining</code></td><td>总额 / 已用 / 剩余（填路径，数字或数字字符串）</td><td>三选一即可（或与 <code>unlimited</code> 四选一）</td><td>填了其中两项会自动算第三项；都没填且也没填 <code>unlimited</code> 会报错</td></tr>
                <tr><td><code>unlimited</code></td><td>是否无限额（填路径，布尔值或 <code>"true"</code>/<code>"false"</code>）</td><td>可选（可替代上面三项）</td><td>不显示「无限」；为 <code>true</code> 时显示「无限」且不推算金额</td></tr>
                <tr><td><code>label</code></td><td>显示名称（直接写字面文字）</td><td>可选</td><td>不显示自定义名称</td></tr>
                <tr><td><code>unit</code></td><td>金额单位，如 USD / CNY（直接写字面文字）</td><td>可选</td><td>只显示数字，不带单位</td></tr>
                <tr><td><code>resetsAt</code></td><td>重置时间（填路径）</td><td>可选</td><td>不显示重置时间</td></tr>
                <tr><td><code>windows</code></td><td>多周期限额进度条数组，每项含 <code>label</code>、<code>percent</code>（已用 0–100），可选 <code>status</code> / <code>resetsAt</code></td><td>与金额字段多选一（<code>label</code> / <code>percent</code> 必填）</td><td>不显示多窗口进度条</td></tr>
                <tr><td><code>values</code></td><td>额外展示字段：<code>显示名 → 路径</code>，最多 32 个</td><td>可选</td><td>不提取额外字段</td></tr>
                <tr><td><code>compact</code></td><td>只显示剩余额度或窗口列表，设为 <code>true</code></td><td>可选</td><td>默认逐项显示金额明细</td></tr>
              </tbody>
            </table>
            <p><b>异常：</b>路径不存在、值类型不对、响应不是 JSON，额度查询会失败并显示错误；路径值为 <code>null</code> 视为未设置；留空整个格式则不解析，只显示原始响应。</p>
            <div class="quota-example">
              <b>示例 · 服务商返回数组里的余额字符串</b>
              <pre>服务商响应 &#123;"data":&#123;"balance_infos":[&#123;"total_balance":"12.50"&#125;]&#125;&#125;
格式 &#123;"label":"账户余额","unit":"CNY","remaining":"data.balance_infos[0].total_balance"&#125;
网关输出 &#123;"label":"账户余额","unit":"CNY","remaining":12.5,"summary":"账户余额：剩余 12.5 CNY"&#125;</pre>
            </div>
            <div class="quota-example">
              <b>示例 · 只给总额和已用，自动算出剩余</b>
              <pre>服务商响应 &#123;"data":&#123;"limit":20,"used":5.5&#125;&#125;
格式 &#123;"unit":"USD","total":"data.limit","used":"data.used"&#125;
网关输出 &#123;"unit":"USD","total":20,"used":5.5,"remaining":14.5,"summary":"剩余 14.5 USD · 已用 5.5 / 20 USD"&#125;</pre>
            </div>
            <div class="quota-example">
              <b>示例 · 5 小时 / 每周 / 每月限额进度条</b>
              <pre>响应 &#123;"usage":&#123;"rolling":&#123;"percent":2,"resetsAt":"2026-12-25T06:11:44Z"&#125;,"weekly":&#123;"percent":37&#125;&#125;&#125;
格式 &#123;"label":"套餐用量","windows":[&#123;"label":"5 小时","percent":"usage.rolling.percent","resetsAt":"usage.rolling.resetsAt"&#125;,&#123;"label":"每周","percent":"usage.weekly.percent"&#125;]&#125;
网关输出 &#123;"windows":[&#123;"label":"5 小时","percent":2&#125;,&#123;"label":"每周","percent":37&#125;]&#125;</pre>
            </div>
            <div class="quota-example">
              <b>示例 · 无限额标记 + 额外字段</b>
              <pre>服务商响应 &#123;"plan":"pro","quota":&#123;"unlimited":false,"limit":1000,"spent":250,"window":"monthly"&#125;&#125;
格式 &#123;"unit":"tokens","total":"quota.limit","used":"quota.spent","unlimited":"quota.unlimited","values":&#123;"plan":"plan","window":"quota.window"&#125;&#125;
网关输出 &#123;"unit":"tokens","total":1000,"used":250,"remaining":750,"unlimited":false,"values":&#123;"plan":"pro","window":"monthly"&#125;&#125;</pre>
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
