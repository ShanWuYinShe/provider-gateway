import { mount } from 'svelte';
import App from './App.svelte';
import { trackWindowFocus } from './lib/window.js';
import './style.css';

// 外观跟随系统：主题与平台标记在 index.html 的 <head> 里同步定好了
// （module 脚本是 deferred 的，等它执行时首帧已经按浅色令牌画过，主题必须更早）。
// 这里只负责把 App 挂上去，以及窗口失焦时按钮变灰。
trackWindowFocus();

const app = mount(App, { target: document.getElementById('app') });
export default app;
