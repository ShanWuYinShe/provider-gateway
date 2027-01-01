<script>
  import SecretToggle from './SecretToggle.svelte';

  // 统一的密钥展示：已配置 → 圆点/明文（眼睛切换）；未配置 → 空白输入框。
  let {
    id = undefined,
    mode = 'edit',        // edit = 可编辑输入框；masked = 只读展示已配置的密钥
    value = '',
    set = false,          // 后端是否已配置密钥
    visible = false,      // 眼睛状态
    busy = false,
    disabled = false,
    label = '密钥',
    placeholder = '输入密钥',
    oninput = () => {},
    ontoggle = () => {}
  } = $props();

  const DOTS = '••••••••••••';
  let shown = $derived(mode === 'masked' ? (visible ? value : DOTS) : value);
  let toggleable = $derived(Boolean(set || visible || value));
</script>

<div class={"key-input-wrap" + (toggleable ? " has-toggle" : "")}>
  <input {id}
    type={visible ? 'text' : 'password'}
    value={shown}
    readonly={mode === 'masked'}
    {disabled}
    autocomplete="off" spellcheck="false"
    placeholder={placeholder}
    aria-label={label}
    oninput={(ev) => oninput(ev.currentTarget.value)} />
  {#if toggleable}
    <SecretToggle {visible} {label} {disabled} onclick={ontoggle} />
  {/if}
</div>
