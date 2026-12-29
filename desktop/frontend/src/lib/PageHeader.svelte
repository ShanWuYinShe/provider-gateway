<script>
  let { title = '', subtitle = '', id = undefined, children = undefined } = $props();
</script>

<header class="page-head">
  <div class="page-head-text">
    <h1 class="page-title" {id}>{title}</h1>
    {#if subtitle}<p class="page-subtitle">{subtitle}</p>{/if}
  </div>
  {#if children}
    <div class="page-head-actions">
      {@render children()}
    </div>
  {/if}
</header>
