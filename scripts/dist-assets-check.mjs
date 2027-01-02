#!/usr/bin/env node
// 产物卫生门禁：dist/assets 里不允许出现当前构建用不到的文件。
//
// 理由：前端产物的文件名带内容哈希（index-<hash>.js/css），每次构建都换名字。
// vite 的 emptyOutDir 关着（为了保住版本控制的 dist/.gitkeep），旧 chunk 会一直留在
// dist/assets 里；desktop/main.go 用 //go:embed all:frontend/dist 把整个 dist 嵌进
// 二进制，于是旧 chunk 会被一起塞进 App —— 运行时没人加载，却撑大二进制，
// 还留着早已删掉的文案。
//
// 判据：从 dist/index.html 出发做可达性遍历（HTML → 它引用的 chunk → chunk 里
// 再引用的 chunk，迭代到不动点），遍历不到的文件才算陈旧。
// 之所以要遍历而不是"看 HTML 引用了谁"，是因为将来有人写动态 import 时，额外的
// chunk 由 JS 引用、不出现在 HTML 里，只按 HTML 判会误报。
import { existsSync, readFileSync, readdirSync, statSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

// 仓库根目录必须用 fileURLToPath 换算，不能直接取 URL 的 pathname：
// pathname 在 Windows 上是 "/D:/a/repo/scripts/..." 这种带前导斜杠的盘符路径，
// 拼出来的路径 existsSync 恒为 false —— 门禁会「什么都没查到」却照样通过。
const REPO = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const DIST = join(REPO, 'desktop/frontend/dist');
const ASSETS = join(DIST, 'assets');
const HTML = join(DIST, 'index.html');

// chunk 之间的引用在产物里就是明文路径：assets/<文件名>。
const ASSET_REF = /assets\/([A-Za-z0-9._-]+)/g;
// CSS 里的相对资源引用：url(./xxx.woff2)，相对于 assets 目录。
const URL_REF = /url\(\s*['"]?\.\/([^'")]+)['"]?\s*\)/g;
// 这些后缀当作文本扫引用关系；二进制资源扫了也读不出引用，忽略即可。
const TEXT_EXT = new Set(['.js', '.mjs', '.css', '.html', '.json', '.map', '.txt', '.svg']);

function collectRefs(text) {
  const names = new Set();
  for (const m of text.matchAll(ASSET_REF)) names.add(m[1]);
  for (const m of text.matchAll(URL_REF)) names.add(m[1]);
  return names;
}

// dist 目录本身是版本控制的（里面有 .gitkeep），任何 checkout 都该有它。
// 没有的话不是「还没构建」，而是路径解析出了问题 —— 必须报错，
// 不能静默放过，否则门禁在 Windows 上会一路假装通过。
if (!existsSync(DIST)) {
  console.error('dist-assets-check: 找不到 desktop/frontend/dist —— 路径解析有问题');
  process.exit(1);
}

if (!existsSync(HTML)) {
  // 全新 clone：前端还没构建过，dist 里只有 .gitkeep，没有产物可查。
  console.log('dist-assets-check: 跳过（没有 desktop/frontend/dist/index.html，前端还没构建）');
  process.exit(0);
}

if (!existsSync(ASSETS)) {
  console.error('dist-assets-check: 有 index.html 却没有 assets 目录，产物不完整');
  process.exit(1);
}

const onDisk = [];
for (const name of readdirSync(ASSETS)) {
  if (statSync(join(ASSETS, name)).isFile()) onDisk.push(name);
}

const reachable = new Set();
const missing = [];
const queued = new Set();

function push(name) {
  if (!name || queued.has(name)) return;
  const full = join(ASSETS, name);
  if (!existsSync(full)) {
    if (!missing.includes(name)) missing.push(name);
    return;
  }
  queued.add(name);
}

for (const name of collectRefs(readFileSync(HTML, 'utf8'))) push(name);

// 迭代到不动点：HTML 引用 chunk，chunk 再引用 chunk。
while (queued.size) {
  const name = [...queued][0];
  queued.delete(name);
  reachable.add(name);
  const dot = name.lastIndexOf('.');
  const ext = dot === -1 ? '' : name.slice(dot);
  if (!TEXT_EXT.has(ext)) continue;
  for (const ref of collectRefs(readFileSync(join(ASSETS, name), 'utf8'))) push(ref);
}

const stale = onDisk.filter((n) => !reachable.has(n));

if (missing.length) {
  console.error('dist-assets-check: 产物引用了不存在的文件：');
  for (const n of missing) console.error('  - assets/' + n);
  console.error('  修复：重新构建前端（cd desktop/frontend && npm run build）。');
  process.exit(1);
}

if (stale.length) {
  console.error('dist-assets-check: dist/assets 里有 ' + stale.length + ' 个当前构建用不到的文件：');
  for (const n of stale.slice(0, 20)) console.error('  - assets/' + n);
  if (stale.length > 20) console.error('  … 另有 ' + (stale.length - 20) + ' 个');
  console.error('  它们会被 //go:embed all:frontend/dist 一起塞进二进制（运行时没人加载）。');
  console.error('  修复：让 vite 构建前清空 dist（见 desktop/frontend/vite.config.js 的 clean-stale-dist 插件）。');
  process.exit(1);
}

console.log(
  'dist-assets-check: 通过（dist/assets ' + onDisk.length + ' 个文件，全部被当前 index.html 可达）'
);
