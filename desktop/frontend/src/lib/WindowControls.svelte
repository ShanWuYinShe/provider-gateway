<script>
  import { isDarwin, toggleWindowZoom, minimiseWindow, hideWindowToTray } from './window.js';
</script>

{#if isDarwin()}
  <div class="window-controls" role="group" aria-label="窗口控制">
    <button type="button" class="window-btn window-btn-close" title="关闭（收进托盘继续运行）"
      aria-label="关闭窗口" onclick={hideWindowToTray}></button>
    <button type="button" class="window-btn window-btn-min" title="最小化"
      aria-label="最小化窗口" onclick={minimiseWindow}></button>
    <button type="button" class="window-btn window-btn-zoom" title="缩放窗口"
      aria-label="缩放窗口" onclick={toggleWindowZoom}></button>
  </div>
{/if}
