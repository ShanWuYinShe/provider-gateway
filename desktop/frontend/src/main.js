import { mount } from 'svelte';
import App from './App.svelte';
import { trackWindowFocus } from './lib/window.js';
import './style.css';

// macOS 的原生标题栏是透明且内容铺满整窗，交通灯压在侧栏首行左侧；
// 其它平台的原生标题栏在内容上方，不需要为交通灯让位。
const isMac = /Mac/i.test(navigator.platform || '') || /Mac/i.test(navigator.userAgent || '');
document.documentElement.dataset.platform = isMac ? 'darwin' : 'other';

// 外观跟随系统：CSS 里用 html[data-theme="dark"] 覆盖颜色令牌。
// 不用 @media (prefers-color-scheme) 直接写 —— 令牌解析脚本按「块」解析 CSS，
// 嵌套在 @media 里的块会被误认成 :root，两套门禁脚本对同一个文件的理解就会打架。
// 这里由 JS 判断系统外观，写成与平台标记同形状的 data-theme 属性。
const darkQuery = typeof matchMedia === 'function' ? matchMedia('(prefers-color-scheme: dark)') : null;
function syncTheme() {
  document.documentElement.dataset.theme = darkQuery && darkQuery.matches ? 'dark' : 'light';
}
syncTheme();
if (darkQuery) {
  // 系统外观在运行中切换时要立刻跟上。
  const onChange = () => syncTheme();
  if (darkQuery.addEventListener) darkQuery.addEventListener('change', onChange);
  else if (darkQuery.addListener) darkQuery.addListener(onChange);
}

// 应用失焦时窗口按钮变灰：与 macOS 原生的非活跃窗口一致。
trackWindowFocus();

const app = mount(App, { target: document.getElementById('app') });
export default app;
