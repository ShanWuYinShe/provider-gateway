<script>
  import { icon } from './utils.js';
  let { name = 'info', size = 14, ...rest } = $props();
</script>
<span class="icon" {...rest}>{@html icon(name, size)}</span>
<style>
  .icon { display: inline-flex; align-items: center; flex-shrink: 0; line-height: 0; }
</style>
