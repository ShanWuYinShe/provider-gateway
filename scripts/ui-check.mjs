#!/usr/bin/env node
// 视觉回归检查：把当前界面渲染出来，和已签收的基线图逐像素比对。
//
// 它保证的是"App 不会无意间变样"——比的是 App↔App 基线，不是 Figma↔App。
// Figma 侧的一致性由 design-check（令牌读回）负责，两者互补、不可互相替代。
//
// 用法：
//   node scripts/ui-check.mjs              比对；有差异则打印包围盒并写出 diff 图
//   node scripts/ui-check.mjs --accept     用当前渲染覆盖基线（差异会进 PR diff，需评审）
//   node scripts/ui-check.mjs --accept --force  单页变化超过 20% 时强制覆盖
import { spawn } from 'node:child_process';
import { createServer } from 'node:http';
import { readFile, writeFile, mkdir, readdir } from 'node:fs/promises';
import { existsSync } from 'node:fs';
import { extname, join, resolve, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import { launchChrome, capturePage } from './lib/cdp.mjs';
import { ensureChrome, CHROME_VERSION } from './lib/chrome-for-testing.mjs';
import { decodePNG, encodePNG, diffPNG } from './lib/png.mjs';
import { parseTokens, readCss, canonicalState, hashState } from './lib/design-tokens.mjs';

const REPO = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const FRONTEND = join(REPO, 'desktop/frontend');
const DIST = join(FRONTEND, 'preview-dist');
const BASE_DIR = join(REPO, 'design/screenshots');
const DIFF_DIR = join(REPO, '.verify/ui-diff');
// 每个视图：name 是基线图文件名，query 是预览页的查询串。
// 导出页拆出多个视图：DSH 标签页，以及校验结果块的三种状态
// （校验要调真实客户端，preview 点不出真实结果，只能直接渲染状态）。
const VIEWS = [
  { name: 'providers' },
  { name: 'quotas' },
  { name: 'exports' },
  { name: 'exports-dsh', query: 'view=exports&harness=dsh' },
  // 校验结果块在按钮行下方，默认视口拍不到；这几个视图把视口拉高，
  // 让三种状态都真正进基线（校验要调真实客户端，preview 点不出真实结果）。
  { name: 'exports-verify-ok', query: 'view=exports&harness=dsh&verify=ok', height: 1000 },
  { name: 'exports-verify-mismatch', query: 'view=exports&harness=dsh&verify=mismatch', height: 1300 },
  { name: 'exports-verify-unavailable', query: 'view=exports&harness=dsh&verify=unavailable', height: 1000 },
  // Codex 侧多一块「接线问题」：校验结果里字段差异与接线要分开列，
  // 这一页盯着它，免得这块界面只在真机上才看得见。
  { name: 'exports-verify-codex-mismatch', query: 'view=exports&verify=mismatch', height: 1460 },
  // 导出预览面板：Codex 侧是行级差异，DSH 侧是整块托管块。
  { name: 'exports-preview-codex', query: 'view=exports&preview=codex', height: 1260 },
  { name: 'exports-preview-dsh', query: 'view=exports&harness=dsh&preview=dsh', height: 1460 },
  // 预览过期那一支：模型或设置变了，指纹对不上，面板必须说「已过期」而不是给旧结果。
  { name: 'exports-preview-stale', query: 'view=exports&preview=stale', height: 1220 },
  // 每个模型支持的上下文大小列表与默认值选择：这是用户明确要的界面，
  // 必须有一张基线盯着，别只在真机上偶尔看到。
  { name: 'providers-context', query: 'view=providers&context=1', height: 900 },
  // 导出文件在磁盘上的真实内容：这是「界面之外的另一份事实」，
  // 两者对不上时用户要能一眼看出来。
  { name: 'exports-file', query: 'view=exports&file=codex', height: 1420 },
  // 同一块面板的另一种状态：磁盘上的文件与当前设置一致。
  { name: 'exports-file-dsh', query: 'view=exports&harness=dsh&file=dsh', height: 1420 },
  // 这两个分支也得有渲染证据：文件还不存在、内容被遮住/截断。
  { name: 'exports-file-missing', query: 'view=exports&file=missing', height: 1140 },
  { name: 'exports-file-caveat', query: 'view=exports&file=caveat', height: 1420 },
  // 自动同步没能更新导出文件时，导出页必须说清楚原因（后台刷新那条路不会弹窗）。
  { name: 'exports-sync-error', query: 'view=exports&harness=dsh&syncerr=1', height: 1000 },
  { name: 'settings' }
];
const WIDTH = 1120;
const HEIGHT = 780;
const SCALE = 1;

// 阈值（依据见 design/ui-check.json 里的实测记录）：
// 单通道差 ≤ 8/255 视为同一像素（抗锯齿噪声级别）。
// 判定用「变化像素数」和「变化占比」双阈值：
// 只看占比会漏掉「少量元素的小改动」（例如圆角 8→10px 只影响一个元素，
// 占全图 0.015%，但确实是可见改动）；只看绝对数又会被大面积改动淹没。
// 任一超限即失败。
const CHANNEL_TOLERANCE = 8;
const MAX_CHANGED_RATIO = 0.001;
const MAX_CHANGED_PIXELS = 40;
// 单页变化超过 20% 需要 --force：这种量级通常是重做而非微调，必须显式确认。
const FORCE_RATIO = 0.2;

const MIME = { '.html': 'text/html; charset=utf-8', '.js': 'text/javascript; charset=utf-8', '.css': 'text/css; charset=utf-8', '.json': 'application/json', '.svg': 'image/svg+xml', '.png': 'image/png', '.woff2': 'font/woff2' };

const args = process.argv.slice(2);
const ACCEPT = args.includes('--accept');
const FORCE = args.includes('--force');
const only = args.filter((a) => !a.startsWith('-'));
const views = only.length ? VIEWS.filter((v) => only.includes(v.name)) : VIEWS;

function run(cmd, argv, opts = {}) {
  return new Promise((res, rej) => {
    const child = spawn(cmd, argv, { cwd: FRONTEND, stdio: 'inherit', ...opts });
    child.on('exit', (code) => (code === 0 ? res() : rej(new Error(cmd + ' 退出码 ' + code))));
  });
}

function serve(root) {
  return new Promise((res) => {
    const server = createServer(async (req, rq) => {
      try {
        const url = new URL(req.url, 'http://127.0.0.1');
        let p = join(root, decodeURIComponent(url.pathname));
        if (url.pathname === '/' || url.pathname === '') p = join(root, 'preview/index.html');
        const body = await readFile(p);
        rq.writeHead(200, { 'content-type': MIME[extname(p)] || 'application/octet-stream' });
        rq.end(body);
      } catch {
        rq.writeHead(404);
        rq.end('not found');
      }
    });
    server.listen(0, '127.0.0.1', () => res({ server, port: server.address().port }));
  });
}

async function chromeVersion(bin) {
  if (!bin) return 'unknown';
  try {
    const { execFileSync } = await import('node:child_process');
    return execFileSync(bin, ['--version'], { encoding: 'utf8' }).trim();
  } catch {
    return 'unknown';
  }
}

// 渲染器版本必须固定：像素基线要能在 CI 与本地比对，就不能依赖各机器上
// 各自安装的 Chrome（版本会漂移）。用 Chrome for Testing 锁定同一构建。
// CHROME_BIN 可覆盖，方便本机调试时用日常浏览器。
async function resolveChrome() {
  if (process.env.CHROME_BIN) return { bin: process.env.CHROME_BIN, pinned: false };
  try {
    const bin = await ensureChrome();
    return { bin, pinned: true };
  } catch (e) {
    console.warn('ui-check: 获取固定版本 Chrome 失败（' + e.message + '），改用系统 Chrome。');
    console.warn('          渲染结果可能与其他机器不可比。');
    return { bin: null, pinned: false };
  }
}

// 把 diff 掩膜写成 PNG：变化像素标红，未变像素保留灰度底图，方便肉眼定位。
function writeDiff(mask, width, height, file) {
  return writeFile(file, encodePNG({ width, height, channels: 4, data: mask }));
}

async function main() {
  // 令牌哈希：令牌变了说明设计意图变了，基线理应重新签收——单独提示，不混进像素差异里。
  const tokensHash = hashState(canonicalState(parseTokens(readCss())));

  console.log('ui-check: 构建预览包…');
  await run('npx', ['vite', 'build', '--config', 'vite.preview.config.js']);

  const { server, port } = await serve(DIST);
  const { bin: chromeBin, pinned } = await resolveChrome();
  const { client, close } = await launchChrome({ env: { TZ: 'Asia/Shanghai' }, chromeBin });
  await mkdir(BASE_DIR, { recursive: true });
  await mkdir(DIFF_DIR, { recursive: true });

  const results = [];
  let rejected = false;
  // 基线已过期时（上次签收后代码又改过），再谈 20% 重做门槛没有意义：
  // 此时的"大变化"是历史欠账，不是这一次改动的量级。
  let staleBaseline = false;
  {
    const sidecarPath = join(BASE_DIR, 'baseline.json');
    if (existsSync(sidecarPath)) {
      try {
        const prev = JSON.parse(await readFile(sidecarPath, 'utf8'));
        staleBaseline = Boolean(prev.tokensHash && prev.tokensHash !== tokensHash);
      } catch {
        staleBaseline = true;
      }
    }
  }
  if (ACCEPT && staleBaseline) {
    console.warn('ui-check: 基线的令牌哈希与当前 CSS 不一致（基线已过期），本次重新签收全部界面。');
    console.warn('          变化量不再套用 20% 重做门槛——那衡量的是历史欠账，不是这次改动。');
  }
  // accept 走两阶段：先把所有页面渲染并校验通过，再统一写盘。
  // 否则会出现「部分页面更新、部分没更新」的新旧混用基线。
  const pending = new Map();
  try {
    for (const view of views) {
      const name = view.name;
      const query = view.query || 'view=' + name;
      const png = await capturePage(client, {
        url: `http://127.0.0.1:${port}/preview/index.html?${query}`,
        width: WIDTH,
        height: view.height || HEIGHT,
        scale: SCALE
      });
      const baseFile = join(BASE_DIR, name + '.png');
      if (ACCEPT) {
        // 覆盖前先量一下与旧基线的差距：超 20% 属于重做级别，必须显式 --force。
        if (existsSync(baseFile) && !FORCE && !staleBaseline) {
          const old = decodePNG(await readFile(baseFile));
          const now = decodePNG(png);
          if (old.width === now.width && old.height === now.height) {
            const delta = diffPNG(old, now, CHANNEL_TOLERANCE);
            if (delta.ratio > FORCE_RATIO) {
              console.error(`ui-check: ${name} 变化 ${(delta.ratio * 100).toFixed(1)}%，超过 ${(FORCE_RATIO * 100).toFixed(0)}% 的强制确认门槛。`);
              console.error('          确认这是预期重做后，重跑并加 --force。');
              rejected = true;
              continue;
            }
          }
        }
        pending.set(baseFile, png);
        results.push({ view: name, accepted: true, ratio: 0, changed: 0 });
        console.log(`  ${name}: 待签收 → ${baseFile}`);
        continue;
      }
      if (!existsSync(baseFile)) {
        console.error(`ui-check: 缺少基线图 ${baseFile}`);
        console.error('          先跑一次：node scripts/ui-check.mjs --accept');
        process.exitCode = 1;
        continue;
      }
      const base = decodePNG(await readFile(baseFile));
      const cur = decodePNG(png);
      if (base.width !== cur.width || base.height !== cur.height) {
        console.error(`ui-check: ${name} 尺寸不一致（基线 ${base.width}x${base.height}，当前 ${cur.width}x${cur.height}），无法比对`);
        process.exitCode = 1;
        continue;
      }
      const d = diffPNG(base, cur, CHANNEL_TOLERANCE);
      const failed = d.ratio > MAX_CHANGED_RATIO || d.changed > MAX_CHANGED_PIXELS;
      let diffFile = null;
      if (d.changed > 0) {
        diffFile = join(DIFF_DIR, name + '.diff.png');
        await writeDiff(d.mask, d.width, d.height, diffFile);
      }
      results.push({ view: name, failed, ratio: d.ratio, changed: d.changed, box: d.box, maxDelta: d.maxDelta, diffFile });
      const pct = (d.ratio * 100).toFixed(3);
      if (failed) {
        console.error(`  ${name}: 差异 ${d.changed} 像素（${pct}%；阈值 ${MAX_CHANGED_PIXELS} 像素 或 ${(MAX_CHANGED_RATIO * 100).toFixed(3)}%）→ ${diffFile}`);
        if (d.box) console.error(`      包围盒 x=${d.box.x} y=${d.box.y} w=${d.box.w} h=${d.box.h}，最大通道差 ${d.maxDelta}`);
      } else {
        console.log(`  ${name}: 通过（差异 ${d.changed} 像素，${pct}%）`);
      }
    }
  } finally {
    await close();
    server.close();
  }

  // 基线 sidecar：记录签收时的环境与令牌状态，让"基线过期"能被发现而不是静默通过。
  const sidecarFile = join(BASE_DIR, 'baseline.json');
  if (ACCEPT) {
    // 有页面被门槛拦下时不写 sidecar：否则基线图没更新、签收信息却记了新状态，
    // 下次比对会拿旧图当新基线，还提示"环境一致"——比没有门禁更危险。
    if (rejected) {
      console.error('ui-check: 有页面未通过覆盖门槛，基线未签收（图片与 baseline.json 都没有更新）。');
      console.error('          确认全部改动都是预期后再重跑（必要时加 --force）。');
      process.exitCode = 1;
      return;
    }
    for (const [file, png] of pending) {
      await writeFile(file, png);
      console.log(`  已写入 ${file}`);
    }
    const sidecar = {
      acceptedAt: new Date().toISOString(),
      platform: process.platform,
      arch: process.arch,
      chrome: await chromeVersion(chromeBin),
      chromePinned: pinned,
      chromeVersion: CHROME_VERSION,
      viewport: { width: WIDTH, height: HEIGHT, scale: SCALE },
      timezone: 'Asia/Shanghai',
      tokensHash,
      tolerance: { channel: CHANNEL_TOLERANCE, maxChangedRatio: MAX_CHANGED_RATIO, maxChangedPixels: MAX_CHANGED_PIXELS },
      views
    };
    await writeFile(sidecarFile, JSON.stringify(sidecar, null, 2) + '\n');
    console.log(`ui-check: 基线已签收 → ${sidecarFile}`);
    return;
  }

  if (existsSync(sidecarFile)) {
    const sidecar = JSON.parse(await readFile(sidecarFile, 'utf8'));
    const notes = [];
    if (sidecar.tokensHash && sidecar.tokensHash !== tokensHash) {
      notes.push(`令牌已变（基线 ${String(sidecar.tokensHash).slice(0, 12)} → 当前 ${tokensHash.slice(0, 12)}），基线可能已过期`);
    }
    const chrome = await chromeVersion(chromeBin);
    if (sidecar.chrome && chrome !== 'unknown' && sidecar.chrome !== chrome) {
      notes.push(`Chrome 版本与签收时不同（${sidecar.chrome} → ${chrome}），像素差异可能来自渲染环境而非代码`);
    }
    if (sidecar.tokensHash === tokensHash && sidecar.chrome === chrome) {
      notes.push('基线环境一致（渲染器版本 + 令牌哈希），本次比对可信');
    }
    for (const n of notes) console.warn('ui-check: 提示：' + n);
  }

  const failedOnes = results.filter((r) => r.failed);
  if (failedOnes.length) {
    console.error('');
    console.error(`ui-check: ${failedOnes.length} 个界面与基线不一致：`);
    for (const r of failedOnes) {
      console.error(`  ${r.view}: 变化 ${r.changed} 像素（${(r.ratio * 100).toFixed(3)}%）`);
    }
    console.error('  若这是预期改动，跑 node scripts/ui-check.mjs --accept 重新签收基线（diff 会进 PR 评审）。');
    process.exitCode = 1;
  } else {
    console.log(`ui-check: 全部通过（${results.length} 个界面）`);
  }
}

await main();
