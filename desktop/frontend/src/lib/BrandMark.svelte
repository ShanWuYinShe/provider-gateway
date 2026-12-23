<script>
  let { size = 22 } = $props();
</script>

<!-- Geometry is shared with desktop/build/brandmark.svg and the generated app/tray assets. -->
<svg viewBox="0 0 24 24" width={size} height={size} aria-hidden="true" focusable="false">
  <g fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
    <path d="M4.4 6.1H8.2C11.7 6.1 11 12 14.3 12H19.6"/>
    <path d="M4.4 17.9H8.2C11.7 17.9 11 12 14.3 12H19.6"/>
  </g>
  <g fill="currentColor">
    <circle cx="4.4" cy="6.1" r="2.1"/>
    <circle cx="4.4" cy="17.9" r="2.1"/>
    <circle cx="19.6" cy="12" r="2.1"/>
  </g>
</svg>
