// 窗口控制：macOS 自绘窗口按钮 + 标题栏双击缩放。
//
// 透明标题栏窗口里 macOS 的系统交通灯始终会被画出来（失焦时是很淡的灰影，
// 聚焦时是实心红黄绿），和界面上自绘的那套会叠成"两层灯"；原生那套由
// window_darwin.go 藏掉，我们这套保证任何时候都看得见、行为也可控。

// 平台判断要惰性求值：main.js 是在模块体里设置 dataset.platform 的，
// 而 ES 模块的 import 会先于模块体执行，模块顶层读到的一定是空值。
export function isDarwin() {
  return typeof document !== 'undefined' && document.documentElement.dataset.platform === 'darwin';
}

function app() {
  return typeof window !== 'undefined' && window.go && window.go.main ? window.go.main.App : null;
}

export function toggleWindowZoom() {
  const api = app();
  if (!api || typeof api.ToggleWindowZoom !== 'function') return;
  Promise.resolve(api.ToggleWindowZoom()).catch(() => {});
}

export function minimiseWindow() {
  const api = app();
  if (!api || typeof api.MinimiseWindow !== 'function') return;
  Promise.resolve(api.MinimiseWindow()).catch(() => {});
}

export function hideWindowToTray() {
  const api = app();
  if (!api || typeof api.HideWindowToTray !== 'function') return;
  Promise.resolve(api.HideWindowToTray()).catch(() => {});
}

// 双击标题栏切换缩放：落在按钮、链接、输入框上时不触发。
export function onTitleBarDoubleClick(ev) {
  if (ev.defaultPrevented) return;
  const target = ev.target;
  if (target && typeof target.closest === 'function') {
    if (target.closest('button, a, input, textarea, select, [data-no-zoom]')) return;
  }
  ev.preventDefault();
  // 双击在「选词」之后才触发，preventDefault 拦不住已经产生的选区：
  // 这里再清一次，避免标题栏里双击空白时顺手把旁边的文字选中。
  try { window.getSelection?.()?.removeAllRanges(); } catch { /* 老 WebView 没有 Selection */ }
  toggleWindowZoom();
}

// 应用失焦时标记到 <html>：窗口按钮需要跟着变灰（与 macOS 原生一致）。
export function trackWindowFocus() {
  if (typeof window === 'undefined' || typeof document === 'undefined') return;
  const sync = () => {
    document.documentElement.dataset.appFocus = document.hasFocus() ? 'true' : 'false';
  };
  window.addEventListener('focus', sync);
  window.addEventListener('blur', sync);
  sync();
}
