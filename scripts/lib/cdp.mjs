// 极简 CDP 客户端：用 Node 内置 WebSocket 驱动无头 Chrome。
// 不用 --screenshot：它的视口尺寸和实际布局对不上，必须用
// Emulation.setDeviceMetricsOverride + Page.captureScreenshot 才有可比像素。
import { spawn } from 'node:child_process';
import { mkdtemp, rm } from 'node:fs/promises';
import { existsSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const CANDIDATES = {
  darwin: [
    '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
    '/Applications/Chromium.app/Contents/MacOS/Chromium',
    '/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge'
  ],
  linux: ['/usr/bin/google-chrome', '/usr/bin/chromium', '/usr/bin/chromium-browser', '/snap/bin/chromium'],
  win32: ['C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe', 'C:\\Program Files (x86)\\Google\\Chrome\\Application\\chrome.exe']
};

export function chromeBinary() {
  if (process.env.CHROME_BIN && existsSync(process.env.CHROME_BIN)) return process.env.CHROME_BIN;
  for (const p of CANDIDATES[process.platform] || []) {
    if (existsSync(p)) return p;
  }
  return null;
}

export async function launchChrome({ env = {}, extraArgs = [], chromeBin = null } = {}) {
  const bin = chromeBin || chromeBinary();
  if (!bin) throw new Error('找不到 Chrome/Chromium，可用 CHROME_BIN 指定路径');
  const userDataDir = await mkdtemp(join(tmpdir(), 'pg-chrome-'));
  const child = spawn(bin, [
    '--headless=new',
    '--remote-debugging-port=0',
    '--user-data-dir=' + userDataDir,
    '--no-first-run',
    '--no-default-browser-check',
    '--disable-gpu',
    '--hide-scrollbars',
    '--force-color-profile=srgb',
    // 降噪：字体渲染提示与次像素抗锯齿会让同一份代码在不同机器/版本上产生细微像素差。
    '--font-render-hinting=none',
    '--disable-lcd-text',
    '--disable-dev-shm-usage',
    ...extraArgs,
    'about:blank'
  ], { env: { ...process.env, ...env }, stdio: ['ignore', 'pipe', 'pipe'] });

  const wsURL = await new Promise((resolve, reject) => {
    let buf = '';
    const timer = setTimeout(() => reject(new Error('等待 Chrome DevTools 端口超时')), 20000);
    child.stderr.on('data', (chunk) => {
      buf += chunk.toString();
      const m = buf.match(/DevTools listening on (ws:\/\/\S+)/);
      if (m) {
        clearTimeout(timer);
        resolve(m[1]);
      }
    });
    child.on('exit', (code) => {
      clearTimeout(timer);
      reject(new Error('Chrome 启动失败，退出码 ' + code + '\n' + buf.slice(-400)));
    });
  });

  const client = await connect(wsURL);
  const close = async () => {
    try { client.ws.close(); } catch {}
    child.kill('SIGTERM');
    await new Promise((r) => setTimeout(r, 200));
    await rm(userDataDir, { recursive: true, force: true });
  };
  return { client, close };
}

function connect(url) {
  return new Promise((resolve, reject) => {
    const ws = new WebSocket(url);
    let seq = 0;
    const pending = new Map();
    const listeners = new Set();
    ws.addEventListener('message', (ev) => {
      const msg = JSON.parse(ev.data);
      if (msg.id && pending.has(msg.id)) {
        const { resolve: res, reject: rej } = pending.get(msg.id);
        pending.delete(msg.id);
        if (msg.error) rej(new Error(msg.error.message || JSON.stringify(msg.error)));
        else res(msg.result);
        return;
      }
      for (const fn of listeners) fn(msg);
    });
    ws.addEventListener('error', () => reject(new Error('CDP WebSocket 连接失败')));
    ws.addEventListener('open', () => {
      resolve({
        ws,
        send(method, params = {}, sessionId) {
          const id = ++seq;
          const payload = { id, method, params };
          if (sessionId) payload.sessionId = sessionId;
          return new Promise((res, rej) => {
            pending.set(id, { resolve: res, reject: rej });
            ws.send(JSON.stringify(payload));
          });
        },
        waitFor(method, sessionId, timeoutMs = 30000) {
          return new Promise((res, rej) => {
            const timer = setTimeout(() => {
              listeners.delete(fn);
              rej(new Error('等待事件超时：' + method));
            }, timeoutMs);
            const fn = (msg) => {
              if (msg.method === method && (!sessionId || msg.sessionId === sessionId)) {
                clearTimeout(timer);
                listeners.delete(fn);
                res(msg.params);
              }
            };
            listeners.add(fn);
          });
        },
        on(fn) {
          listeners.add(fn);
          return () => listeners.delete(fn);
        }
      });
    });
  });
}

// 截图前注入：冻结动画/过渡/光标，避免采样到"某一帧"的中间状态。
const FREEZE_CSS = [
  '*, *::before, *::after {',
  '  animation-delay: -1ms !important;',
  '  animation-duration: 1ms !important;',
  '  animation-iteration-count: 1 !important;',
  '  transition-delay: -1ms !important;',
  '  transition-duration: 1ms !important;',
  '  caret-color: transparent !important;',
  '}'
].join('\n');
export async function capturePage(client, { url, width, height, scale = 1, readyExpression = 'window.__previewReady === true', timeoutMs = 40000 }) {
  const { targetId } = await client.send('Target.createTarget', { url: 'about:blank' });
  const { sessionId } = await client.send('Target.attachToTarget', { targetId, flatten: true });
  await client.send('Page.enable', {}, sessionId);
  await client.send('Runtime.enable', {}, sessionId);
  await client.send('Emulation.setDeviceMetricsOverride', {
    width, height, deviceScaleFactor: scale, mobile: false, screenWidth: width, screenHeight: height
  }, sessionId);
  const loaded = client.waitFor('Page.loadEventFired', sessionId, timeoutMs);
  await client.send('Page.navigate', { url }, sessionId);
  await loaded;

// 注入冻结样式：动画与过渡停在确定状态，截图才可复现。
  await client.send('Runtime.evaluate', {
    expression: '(() => { const s = document.createElement("style"); s.textContent = ' + JSON.stringify(FREEZE_CSS) + '; document.head.appendChild(s); })()'
  }, sessionId);

  // 等应用自己报就绪（字体与首帧都稳定），而不是靠固定 sleep 猜。
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    const r = await client.send('Runtime.evaluate', { expression: readyExpression, returnByValue: true }, sessionId);
    if (r && r.result && r.result.value === true) break;
    await new Promise((res) => setTimeout(res, 100));
  }
  const shot = await client.send('Page.captureScreenshot', { format: 'png', captureBeyondViewport: false, fromSurface: true }, sessionId);
  await client.send('Target.closeTarget', { targetId });
  return Buffer.from(shot.data, 'base64');
}
