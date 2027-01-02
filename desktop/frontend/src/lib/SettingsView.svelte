<script>
  import { ui, refresh, call, copyText, showError, confirmDialog } from './store.svelte.js';
  import KeyField from './KeyField.svelte';
  import PageHeader from './PageHeader.svelte';
  import Icon from './Icon.svelte';

  let listenInput = $state('');
  let listenDirty = $state(false);
  let proxyInput = $state('');
  let proxyDirty = $state(false);
  let gatewayKey = $state('');
  let gatewayKeyVisible = $state(false);
  let gatewayKeyLoaded = $state(false);
  let gatewayKeyEditing = $state(false);
  let gatewayKeyDirty = $state(false);
  // 两个开关都用 bind:checked 双向绑定：只写 checked=... 的话，
  // 用户点过之后画面会停在旧状态（后端改了也不动）。
  let startGatewayOnLaunch = $state(true);
  let launchAtLogin = $state(false);
  $effect(() => {
    const st = ui.state;
    if (!st) return;
    startGatewayOnLaunch = st.startGatewayOnLaunch !== false;
    launchAtLogin = Boolean(st.autoStart?.enabled);
  });

  $effect(() => {
    const st = ui.state;
    if (!st) return;
    if (!listenDirty) listenInput = st.listen || '';
    if (!proxyDirty) proxyInput = st.proxy || '';
  });

  // 取真实密钥（只在需要显示/编辑时才读一次）。
  async function loadGatewayKey() {
    if (gatewayKeyLoaded) return true;
    try {
      gatewayKey = await window.go.main.App.GetGatewayAPIKey() || '';
      gatewayKeyLoaded = true;
      return true;
    } catch (e) { await showError('读取网关密钥失败', e); return false; }
  }

  // 眼睛：隐藏 → 显示；显示 → 隐藏（非编辑态不留明文）。
  async function toggleGatewayKey() {
    if (gatewayKeyVisible) {
      gatewayKeyVisible = false;
      // 只读展示态才丢弃明文；输入框里的内容要保留。
      if (gatewayKeyMode === 'masked') { gatewayKey = ''; gatewayKeyLoaded = false; }
      return;
    }
    if (!await loadGatewayKey()) return;
    gatewayKeyVisible = true;
  }

  async function startEditGatewayKey() {
    gatewayKeyEditing = true;
    gatewayKeyDirty = false;
    gatewayKeyVisible = false;
    await loadGatewayKey();
  }

  function cancelEditGatewayKey() {
    gatewayKeyEditing = false;
    gatewayKeyDirty = false;
    gatewayKeyVisible = false;
    gatewayKey = '';
    gatewayKeyLoaded = false;
  }

  async function saveGatewayKey() {
    const value = gatewayKey.trim();
    if (!value) { await showError('无法保存网关密钥', '新密钥不能为空；如需移除已保存的密钥请点击「清除密钥」'); return; }
    try {
      await window.go.main.App.SetGatewayAPIKey(value);
      cancelEditGatewayKey();
      await refresh();
    } catch (e) { await showError('设置网关密钥失败', e); }
  }

  async function clearGatewayKey() {
    if (!(await confirmDialog('清除网关密钥？清除后调用网关的客户端将不再需要鉴权信息。', { title: '清除网关密钥', confirmLabel: '清除', danger: true }))) return;
    try {
      await window.go.main.App.SetGatewayAPIKey('');
      cancelEditGatewayKey();
      await refresh();
    } catch (e) { await showError('清除网关密钥失败', e); }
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
  let proxyUnchanged = $derived(proxyInput.trim() === (ui.state?.proxy || '').trim());
  let listenUnchanged = $derived(listenInput.trim() === (ui.state?.listen || '').trim());
  let gatewayKeyMode = $derived(ui.state?.gatewayKeySet && !gatewayKeyEditing ? 'masked' : 'edit');
  let gatewayKeyDraft = $derived(gatewayKey.trim());
</script>

<section class="settings-view" aria-labelledby="settingsTitle">
  <PageHeader id="settingsTitle" title="设置" subtitle="统一管理网关监听、访问密钥与所有请求的网络出口；修改后点击对应保存按钮生效。" />

  <div class="settings-layout">
    <article class="card settings-card" aria-labelledby="settingsNetworkTitle">
      <div class="settings-card-head">
        <div>
          <h2 id="settingsNetworkTitle">上游代理</h2>
          <p>网关发出的所有请求（模型调用、额度查询、WorkBuddy 签到）统一走此代理。</p>
        </div>
        <span class={"chip " + (proxyEnabled ? "chip-success" : "chip-muted")}>
          {proxyEnabled ? '自定义代理' : '跟随系统环境'}
        </span>
      </div>
      <div class="settings-card-body">
        <div class="settings-field-row">
          <label class="settings-field" for="proxyInput">HTTP / HTTPS / SOCKS5 代理地址</label>
        </div>
        <div class="input-group">
          <input id="proxyInput" type="text" spellcheck="false" autocomplete="off"
            placeholder="例如 http://127.0.0.1:7890 或 socks5://127.0.0.1:1080"
            bind:value={proxyInput} oninput={() => { proxyDirty = true; }} />
          <button id="btnProxy" type="button" class="btn btn-primary" aria-label="保存上游代理" disabled={proxyUnchanged} onclick={saveProxy}>保存</button>
        </div>
        <p class="settings-hint">留空并保存即恢复系统环境变量代理（HTTP_PROXY / HTTPS_PROXY）；支持带账号密码的地址。改完立刻生效，不用重启网关或桌面 App。</p>
      </div>
    </article>

    <article class="card settings-card" aria-labelledby="settingsGatewayTitle">
      <div class="settings-card-head">
        <div>
          <h2 id="settingsGatewayTitle">网关接入</h2>
          <p>控制本地网关的监听地址与客户端鉴权密钥。</p>
        </div>
      </div>
      <div class="settings-card-body">
        <div class="settings-field-row">
          <label class="settings-field" for="listenInput">监听地址</label>
          {#if !listenUnchanged}<span class="field-side-meta">当前生效：{ui.state?.listen || '—'}</span>{/if}
        </div>
        <div class="input-group">
          <input id="listenInput" type="text" spellcheck="false" autocomplete="off"
            bind:value={listenInput} oninput={() => { listenDirty = true; }} />
          <button id="btnListen" type="button" class="btn btn-primary" aria-label="保存监听地址" disabled={listenUnchanged} onclick={saveListen}>保存</button>
        </div>
        <p class="settings-hint">默认 <code>127.0.0.1:11435</code>；改为非回环地址（如 <code>0.0.0.0</code>）时务必同时设置网关密钥。</p>

        <div class="settings-field-row settings-divider">
          <label class="settings-field" for="keyInput">网关密钥</label>
          <span class={"chip " + (ui.state?.gatewayKeySet ? "chip-success" : "chip-muted")}>{ui.state?.gatewayKeySet ? '已配置' : '未配置'}</span>
        </div>
        <div class="input-group">
          <KeyField id="keyInput"
            mode={gatewayKeyMode}
            value={gatewayKey}
            set={Boolean(ui.state?.gatewayKeySet)}
            visible={gatewayKeyVisible}
            busy={Boolean(ui.busy.gatewayKey)}
            label="网关密钥"
            placeholder="输入新的网关密钥"
            oninput={(v) => { gatewayKey = v; gatewayKeyDirty = true; }}
            ontoggle={toggleGatewayKey} />
          {#if ui.state?.gatewayKeySet && !gatewayKeyEditing}
            <button id="btnKeyEdit" type="button" class="btn" onclick={startEditGatewayKey}>修改密钥</button>
            <button id="btnKeyClear" type="button" class="btn btn-ghost text-danger" onclick={clearGatewayKey}>清除密钥</button>
          {:else}
            <button id="btnKey" type="button" class="btn btn-primary" aria-label="保存网关密钥" disabled={!gatewayKeyDraft || !gatewayKeyDirty} onclick={saveGatewayKey}>保存</button>
            {#if gatewayKeyEditing}
              <button type="button" class="btn btn-ghost" onclick={cancelEditGatewayKey}>取消</button>
            {/if}
          {/if}
        </div>
        <p class="settings-hint">已配置密钥时点眼睛可显示明文，「修改密钥」可替换、「清除密钥」会移除；客户端使用 <code>Authorization: Bearer &lt;key&gt;</code> 或 <code>x-api-key</code> 调用。</p>
      </div>
    </article>

    <article class="card settings-card" aria-labelledby="settingsStartupTitle">
      <div class="settings-card-head">
        <div>
          <h2 id="settingsStartupTitle">开机与启动</h2>
          <p>让网关一直可用：打开这个 App 就自动跑起来，或登录系统后自动启动它。</p>
        </div>
      </div>
      <div class="settings-card-body">
        <label class="settings-toggle">
          <input type="checkbox" bind:checked={startGatewayOnLaunch}
            onchange={(ev) => call(() => window.go.main.App.SetStartGatewayOnLaunch(ev.currentTarget.checked))} />
          <span class="switch-track" aria-hidden="true"></span>
          <span class="settings-toggle-text">
            <span class="settings-toggle-title">打开这个 App 时自动启动网关</span>
            <span class="settings-toggle-hint">否则要自己点右上角的「启动网关」，请求才发得出去。</span>
          </span>
        </label>

        <label class="settings-toggle">
          <input type="checkbox" bind:checked={launchAtLogin}
            disabled={!ui.state?.autoStart?.supported}
            onchange={(ev) => call(() => window.go.main.App.SetAutoStart(ev.currentTarget.checked))} />
          <span class="switch-track" aria-hidden="true"></span>
          <span class="settings-toggle-text">
            <span class="settings-toggle-title">登录系统后自动启动这个 App</span>
            <span class="settings-toggle-hint">下次登录后自动启动：网关在后台跑，界面随时能从托盘图标点开。</span>
          </span>
        </label>
        {#if ui.state?.autoStart?.detail}
          <p class="settings-hint">{ui.state.autoStart.detail}</p>
        {/if}
      </div>
    </article>

    <article class="card settings-card" aria-labelledby="settingsFileTitle">
      <div class="settings-card-head">
        <div>
          <h2 id="settingsFileTitle">配置文件</h2>
          <p>所有设置自动写入此本地配置文件，CLI 与桌面端可共用。</p>
        </div>
        <button type="button" class="btn btn-small" onclick={() => ui.state?.configPath && copyText(ui.state.configPath, 'config-path')}>
          <Icon name={ui.copied['config-path'] ? 'check' : 'copy'} size={13} />
          {ui.copied['config-path'] ? '已复制' : '复制路径'}
        </button>
      </div>
      <div class="settings-card-body">
        <code class="config-path-code">{ui.state?.configPath || '—'}</code>
      </div>
    </article>
  </div>
</section>
