<script>
  import Icon from './Icon.svelte';

  let { visible = false, label = '密钥', onclick = undefined, ...rest } = $props();
  let action = $derived(visible ? '隐藏' : '显示');
  let command = $derived(action + ' ' + label.trim());
</script>

<button type="button" class={"key-reveal" + (visible ? " is-visible" : "")}
  aria-label={command}
  aria-pressed={visible}
  title={command + '（当前' + (visible ? '已显示' : '已隐藏') + '）'}
  {...rest}
  onclick={onclick}>
  <Icon name={visible ? 'eye' : 'eyeOff'} size={15} />
</button>
