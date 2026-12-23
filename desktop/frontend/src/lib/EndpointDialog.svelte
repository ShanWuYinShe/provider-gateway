<script>
  import { ui, refresh, selectProvider } from './store.svelte.js';
  import Icon from './Icon.svelte';

  let dialogEl;
  let formEl;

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
    catch (e) { return void (ui.endpointError = e.message); }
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
    const btn = formEl.querySelector('#btnEndpointSave');
    btn.disabled = true;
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
      btn.disabled = false;
    }
  }
</script>

<dialog id="endpointDialog" class="endpoint-dialog" bind:this={dialogEl} aria-labelledby="endpointDialogTitle" onclose={() => ui.endpointDialogOpen = false} onclick={(ev) => { if (ev.target === ev.currentTarget) ui.endpointDialogOpen = false; }} tabindex="-1">
  <form id="endpointForm" bind:this={formEl} onsubmit={(ev) => { ev.preventDefault(); submit(); }}>
    <div class="dialog-head">
      <div>
        <h2 id="endpointDialogTitle">{ui.endpointEditingName ? '编辑自定义 API 端点' : '添加自定义 API 端点'}</h2>
        <p class="dialog-hint">接入有公开 API 的其它 Provider。保存后从模型 URL 拉取模型；同协议直通，其它协议由网关翻译。</p>
      </div>
      <button type="button" class="btn btn-small btn-ghost btn-icon" id="btnEndpointClose" aria-label="关闭对话框" onclick={() => ui.endpointDialogOpen = false}>
        <Icon name="x" size={16} />
      </button>
    </div>
    <div class="dialog-body">
      <div id="epError" class="form-error" class:hidden={!ui.endpointError} role="alert">{ui.endpointError}</div>
      <div class="form-grid">
        <label class="form-field"><span>渠道名称 *</span>
          <input id="epName" type="text" bind:value={ui.endpointForm.name} disabled={Boolean(ui.endpointEditingName)} spellcheck="false" autocomplete="off" placeholder="例如 acme" maxlength="64" />
          <small>模型前缀：<code>名称/模型id</code>。仅小写字母、数字、点、下划线和连字符。</small>
        </label>
        <label class="form-field" id="epKeyRow" class:hidden={Boolean(ui.endpointEditingName)}><span>API 密钥（可选）</span>
          <input id="epKey" type="password" bind:value={ui.endpointForm.apiKey} autocomplete="off" placeholder="留空 = 无鉴权" />
          <small>保存到本机配置文件（0600）。添加后也可在渠道卡片上修改。</small>
        </label>
      </div>
      <fieldset class="form-fieldset">
        <legend>支持协议 *（可多选）</legend>
        <div class="protocol-options">
          {#each [['openai', 'OpenAI Chat', 'POST …/chat/completions'], ['anthropic', 'Anthropic Messages', 'POST …/v1/messages'], ['responses', 'OpenAI Responses', 'POST …/responses']] as [proto, label, hint]}
            <label class="protocol-option" class:is-checked={ui.endpointForm.protocols.includes(proto)}>
              <input type="checkbox" name="epProtocol" value={proto} checked={ui.endpointForm.protocols.includes(proto)}
                onchange={(ev) => toggleProtocol(proto, ev.currentTarget.checked)} />
              <span><b>{label}</b><small>{hint}</small></span>
            </label>
          {/each}
        </div>
        <small class="form-hint">勾选的协议都视为该端点每个模型原生支持：入站同协议直通，其它协议由网关翻译到首个勾选的协议（按 OpenAI → Anthropic → Responses 优先）。</small>
      </fieldset>
      <label class="form-field"><span>统一 Base URL *</span>
        <input id="epBaseUrl" type="text" bind:value={ui.endpointForm.baseUrl} spellcheck="false" autocomplete="off" placeholder="https://api.example.com/v1" />
        <small>默认协议 base，也是模型列表与额度 URL 的基址；各协议可在下方单独覆盖。</small>
      </label>
      <fieldset class="form-fieldset">
        <legend>各协议 Base URL（可选，留空使用统一 Base URL）</legend>
        <div class="form-grid">
          <label class="form-field"><span>OpenAI Chat Base URL</span><input id="epUrlOpenai" type="text" value={(ui.endpointForm.protocolUrls || {}).openai || ''} oninput={(ev) => setProtocolUrl('openai', ev.currentTarget.value)} spellcheck="false" autocomplete="off" placeholder="https://api.example.com/v1" /></label>
          <label class="form-field"><span>Anthropic Messages Base URL</span><input id="epUrlAnthropic" type="text" value={(ui.endpointForm.protocolUrls || {}).anthropic || ''} oninput={(ev) => setProtocolUrl('anthropic', ev.currentTarget.value)} spellcheck="false" autocomplete="off" placeholder="https://api.example.com/anthropic" /></label>
          <label class="form-field"><span>OpenAI Responses Base URL</span><input id="epUrlResponses" type="text" value={(ui.endpointForm.protocolUrls || {}).responses || ''} oninput={(ev) => setProtocolUrl('responses', ev.currentTarget.value)} spellcheck="false" autocomplete="off" placeholder="https://api.example.com/v1" /></label>
        </div>
        <small class="form-hint">网关会在 base 后追加协议路径：OpenAI <code>/chat/completions</code> · Anthropic <code>/v1/messages</code> · Responses <code>/responses</code>。这里填 base，不要写完整端点路径。</small>
      </fieldset>
      <label class="form-field"><span>模型列表 URL（可选）</span>
        <input id="epModelsUrl" type="text" bind:value={ui.endpointForm.modelsUrl} spellcheck="false" autocomplete="off" placeholder={"留空 = {Base URL}/models"} />
        <small>GET；支持 OpenAI / Anthropic 格式 <code>&#123;"data":[&#123;"id":"..."&#125;]&#125;</code>。发现后每 30 分钟刷新，失败保留已有模型。</small>
      </label>
      <label class="form-field"><span>额度信息 URL（可选）</span>
        <input id="epQuotaUrl" type="text" bind:value={ui.endpointForm.quotaUrl} spellcheck="false" autocomplete="off" placeholder="留空 = /v1/quota 显示 unsupported" />
        <small>GET；2xx 时 JSON 原文进 <code>/v1/quota</code> 的 <code>details.body</code>，非 JSON 原文进 <code>details.raw</code>。</small>
      </label>
      <label class="form-field"><span>额度响应解析格式（可选，JSON）</span>
        <textarea id="epQuotaFormat" class="code-textarea" rows="7" bind:value={ui.endpointForm.quotaFormat} spellcheck="false" autocomplete="off" placeholder={'{ "unit": "USD", "remaining": "data.balance.remaining" }'}></textarea>
        <small>按 JSON 路径从额度响应取值，结果进 <code>details.quota</code> 并生成 <code>summary</code>。留空 = 不解析（仍看 <code>details.body</code>）。<code>total</code> / <code>used</code> / <code>remaining</code> / <code>unlimited</code> 至少写一个，缺的金额会由另两项推导；加 <code>"compact": true</code> 可只显示一条剩余额度。</small>
      </label>
      <details class="quota-examples">
        <summary>查看 3 组 quotaFormat 示例（点开仿写）</summary>
        <p>路径相对整个响应 JSON；支持 <code>data.balance</code>、<code>data.items[0].total</code>、<code>data["a.b"]</code>，可带 <code>$</code> 前缀。字段值为 <code>null</code> 视为未设置；<code>label</code>、<code>unit</code> 是字面展示文字，<code>values</code> 是「输出名 → 路径」额外取数。</p>
        <div class="quota-example">
          <b>示例 1 · 嵌套余额；只写 total + used，自动算 remaining</b>
          <pre>响应 &#123;"data":&#123;"limit":20,"used":5.5,"resets_at":"2026-01-01T00:00:00Z"&#125;&#125;
格式 &#123;"unit":"USD","total":"data.limit","used":"data.used","resetsAt":"data.resets_at"&#125;</pre>
        </div>
        <div class="quota-example">
          <b>示例 2 · 数组 + 数字字符串</b>
          <pre>响应 &#123;"data":&#123;"balance_infos":[&#123;"currency":"CNY","total_balance":"12.50"&#125;]&#125;&#125;
格式 &#123;"label":"账户余额","unit":"CNY","remaining":"data.balance_infos[0].total_balance"&#125;</pre>
        </div>
        <div class="quota-example">
          <b>示例 3 · unlimited 布尔值 + 额外字段</b>
          <pre>响应 &#123;"plan":"pro","quota":&#123;"unlimited":false,"limit":1000,"spent":250,"window":"monthly"&#125;&#125;
格式 &#123;"unit":"tokens","total":"quota.limit","used":"quota.spent","unlimited":"quota.unlimited","values":&#123;"plan":"plan","window":"quota.window"&#125;&#125;</pre>
        </div>
      </details>
    </div>
    <div class="dialog-actions">
      <button type="button" class="btn" id="btnEndpointCancel" onclick={() => ui.endpointDialogOpen = false}>取消</button>
      <button type="submit" class="btn btn-primary" id="btnEndpointSave">{ui.endpointEditingName ? '保存修改' : '添加端点'}</button>
    </div>
  </form>
</dialog>
