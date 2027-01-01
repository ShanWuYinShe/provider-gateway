import { mount } from 'svelte';
import App from './App.svelte';
import { trackWindowFocus } from './lib/window.js';
import './style.css';

// macOS 的原生标题栏是透明且内容铺满整窗，交通灯压在侧栏首行左侧；
// 其它平台的原生标题栏在内容上方，不需要为交通灯让位。
const isMac = /Mac/i.test(navigator.platform || '') || /Mac/i.test(navigator.userAgent || '');
document.documentElement.dataset.platform = isMac ? 'darwin' : 'other';

// 应用失焦时窗口按钮变灰：与 macOS 原生的非活跃窗口一致。
trackWindowFocus();

const app = mount(App, { target: document.getElementById('app') });
export default app;
