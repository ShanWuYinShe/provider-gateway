<script>
  import { ui, refresh, call, showError } from './store.svelte.js';
  import Icon from './Icon.svelte';
  import SecretToggle from './SecretToggle.svelte';

  let listenInput = $state('');
  let listenDirty = $state(false);
  let proxyInput = $state('');
  let proxyDirty = $state(false);
  let gatewayKey = $state('');
  let gatewayKeyVisible = $state(false);
  let gatewayKeyLoaded = $state(false);

  $effect(() => {
    const st = ui.state;
    if (!st) return;
    if (!listenDirty) listenInput = st.listen || '';
    if (!proxyDirty) proxyInput = st.proxy || '';
  });

  async function toggleGatewayKey() {
    const show = !gatewayKeyVisible;
    if (show && ui.state?.gatewayKeySet && !gatewayKeyLoaded) {
      try {
        gatewayKey = await window.go.main.App.GetGatewayAPIKey();
        gatewayKeyLoaded = true;
      }
      catch (e) { await showError('读取网关密钥失败', e); return; }
    }
    gatewayKeyVisible = show;
  }

  async function saveGatewayKey() {
    const value = gatewayKey.trim();
    try {
      await window.go.main.App.SetGatewayAPIKey(value);
      gatewayKey = '';
      gatewayKeyVisible = false;
      gatewayKeyLoaded = false;
      await refresh();
    } catch (e) { await showError('设置网关密钥失败', e); }
  }

  async function saveListen() {
    const value = listenInput;
    try {
      await window.go.main.App.SetListen(value);
      await refresh();
      if (listenInput === value) listenDirty = false;
    }
    catch (e) { await showError('设置监听地址失败', e); }
  }

  async function saveProxy() {
    const value = proxyInput;
    try {
      await window.go.main.App.SetProxy(value);
      await refresh();
      if (proxyInput === value) proxyDirty = false;
    }
    catch (e) { await showError('设置上游代理失败', e); }
  }

  let proxyEnabled = $derived(Boolean((ui.state?.proxy || '').trim()));
  let showGatewayKeyToggle = $derived(Boolean(ui.state?.gatewayKeySet || gatewayKey));
</script>

<section id="settingsView" class="settings-view" aria-labelledby="settingsTitle">
  <header class="settings-hero">
    <div class="settings-hero-text">
      <h1 id="settingsTitle">设置</h1>
      <p class="settings-lead">统一管理网关监听、鉴权与所有上游请求的网络出口；改动即时写入配置文件。</p>
    </div>
    <span class="hero-chip hero-chip-accent" role="status">配置文件：{ui.state?.configPath || '—'}</span>
  </header>

  <div class="settings-grid">
    <article class="card settings-card" aria-labelledby="settingsNetworkTitle">
      <div class="settings-card-head">
        <div class="settings-icon" aria-hidden="true"><Icon name="network" size={18} /></div>
        <div>
          <h2 id="settingsNetworkTitle">上游代理</h2>
          <p>让网关发出的所有上游请求（模型调用、模型目录、额度查询、WorkBuddy 签到）统一走此代理。</p>
        </div>
        <span class={"chip " + (proxyEnabled ? "chip-success" : "chip-muted")}>
          {proxyEnabled ? '已启用自定义代理' : '跟随系统环境'}
        </span>
      </div>
      <div class="settings-card-body">
        <label class="settings-field" for="proxyInput"><span>HTTP / HTTPS / SOCKS5 代理地址</span></label>
        <div class="input-group">
          <input id="proxyInput" type="text" spellcheck="false" autocomplete="off"
            placeholder="例如 http://127.0.0.1:7890 或 http://user:pass@127.0.0.1:7890"
            bind:value={proxyInput} oninput={() => { proxyDirty = true; }} />
          <button id="btnProxy" type="button" class="btn btn-small" aria-label="保存上游代理" onclick={saveProxy}>保存</button>
        </div>
        <p class="settings-hint">留空并保存即恢复系统环境变量代理（HTTP_PROXY / HTTPS_PROXY）；支持带账号密码的 <code>http://user:pass@host:port</code>。代理热更新无需重启网关或桌面 App。</p>
      </div>
    </article>

    <article class="card settings-card" aria-labelledby="settingsGatewayTitle">
      <div class="settings-card-head">
        <div class="settings-icon" aria-hidden="true"><Icon name="settings" size={18} /></div>
        <div>
          <h2 id="settingsGatewayTitle">网关接入</h2>
          <p>控制本地网关的监听地址与客户端鉴权密钥。</p>
        </div>
      </div>
      <div class="settings-card-body">
        <div class="settings-field-row">
          <label class="settings-field" for="listenInput"><span>监听地址</span></label>
          <span class="chip chip-muted">当前：{ui.state?.listen || '—'}</span>
        </div>
        <div class="input-group">
          <input id="listenInput" type="text" spellcheck="false" autocomplete="off"
            bind:value={listenInput} oninput={() => { listenDirty = true; }} />
          <button id="btnListen" type="button" class="btn btn-small" aria-label="保存监听地址" onclick={saveListen}>保存</button>
        </div>
        <p class="settings-hint">默认 <code>127.0.0.1:11435</code>；改为非回环地址时务必同时设置网关密钥。</p>

        <div class="settings-field-row settings-divider">
          <label class="settings-field" for="keyInput"><span>网关密钥</span></label>
          <span class={"key-status " + (ui.state?.gatewayKeySet ? "is-set" : "is-unset")}>
            {ui.state?.gatewayKeySet ? '已配置' : '未配置'}
          </span>
        </div>
        <div class="input-group">
          <div class={"key-input-wrap" + (showGatewayKeyToggle ? " has-toggle" : "")}>
            <input id="keyInput" type={gatewayKeyVisible ? 'text' : 'password'} autocomplete="off" spellcheck="false" data-gateway-key
              placeholder={ui.state?.gatewayKeySet ? '••••••••••••' : '未设置，输入新的网关密钥'}
              bind:value={gatewayKey} />
            {#if showGatewayKeyToggle}
              <SecretToggle visible={gatewayKeyVisible} label="网关密钥"
                data-action="toggle-gateway-key" onclick={toggleGatewayKey} />
            {/if}
          </div>
          <button id="btnKey" type="button" class="btn btn-small" aria-label="保存网关密钥" onclick={saveGatewayKey}>保存</button>
        </div>
        <p class="settings-hint">留空保存可清除密钥；客户端使用 <code>Authorization: Bearer &lt;key&gt;</code> 或 <code>x-api-key</code> 调用。</p>
      </div>
    </article>
  </div>
</section>
