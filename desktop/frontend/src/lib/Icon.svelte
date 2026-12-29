<script>
  import { ICON_PATHS } from './utils.js';
  let { name = 'info', size = 14, ...rest } = $props();
</script>
<span class="icon" {...rest}>{@html '<svg viewBox="0 0 24 24" width="' + size + '" height="' + size + '" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" focusable="false">' + (ICON_PATHS[name] || '') + '</svg>'}</span>
<style>
  .icon { display: inline-flex; align-items: center; flex-shrink: 0; line-height: 0; }
</style>
