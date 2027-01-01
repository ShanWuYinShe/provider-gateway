// 从 Figma 读回 Sync Manifest（插件写下的清单）。
//
// figma-sync（把设计值写回 CSS）与 figma-verify（比对设计值与 CSS）都要这一步，
// 放一处避免两边口径不一致。
import { execFileSync } from 'node:child_process';
import { existsSync, readFileSync } from 'node:fs';
import { CONFIG_PATH } from './design-tokens.mjs';

export function readConfig() {
  return existsSync(CONFIG_PATH) ? JSON.parse(readFileSync(CONFIG_PATH, 'utf8')) : {};
}

export function resolveFileKey() {
  const config = readConfig();
  return (process.env.FIGMA_FILE_KEY || config.fileKey || '').trim();
}

function callFigma(args) {
  try {
    return execFileSync('mcode-tools', ['connector', 'call', 'connector__figma__get_figma_data', '--args', JSON.stringify(args)], {
      encoding: 'utf8',
      maxBuffer: 64 * 1024 * 1024
    });
  } catch (e) {
    const raw = ((e.stderr || '') + (e.message || '')).toString();
    // 去掉 node/undici 的实验性告警，只留真正的失败原因。
    const lines = raw.split('\n').filter((l) => l.trim() && !/UNDICI-EHPA|trace-warnings/.test(l));
    console.error('调用 Figma 读取失败：' + (lines.join(' ') || '未知错误').slice(0, 400));
    console.error('请确认 design/figma.json 的 fileKey 正确，且该文件对当前 Figma 账号可见。');
    process.exit(1);
  }
}

// 在返回的 JSON 里递归找名为 Sync Manifest 的文本节点。
function findManifest(node, manifestName) {
  if (!node || typeof node !== 'object') return null;
  if (Array.isArray(node)) {
    for (const item of node) {
      const hit = findManifest(item, manifestName);
      if (hit) return hit;
    }
    return null;
  }
  if (node.name === manifestName) {
    const text = node.characters ?? node.text ?? node.content ?? node.value;
    if (typeof text === 'string' && text.includes('pg-design-manifest:')) return text;
  }
  for (const value of Object.values(node)) {
    const hit = findManifest(value, manifestName);
    if (hit) return hit;
  }
  return null;
}

// 读回 Figma 上的清单。清单里是 Figma 变量的真实值（设计师改过的那份）。
export function readManifest({ fileKey, manifestName = 'Sync Manifest' }) {
  const raw = callFigma({ fileKey });
  let parsed;
  try {
    parsed = JSON.parse(raw);
  } catch {
    parsed = raw; // 有些返回是带前缀的文本，退化成整段扫描
  }
  const manifestText = findManifest(parsed, manifestName);
  if (!manifestText) {
    console.error(`在 Figma 文件 ${fileKey} 里没找到 "${manifestName}" 文本节点。请先在 Figma 里运行插件。`);
    process.exit(1);
  }
  const payloadText = manifestText.slice(manifestText.indexOf('pg-design-manifest:') + 'pg-design-manifest:'.length);
  try {
    return JSON.parse(payloadText.trim());
  } catch (e) {
    console.error('Sync Manifest 内容不是合法 JSON（可能被截断）：' + e.message);
    process.exit(1);
  }
}

// 清单里的变量：{ name, type, value, missing } 的 Map
export function manifestVars(manifest) {
  const map = new Map();
  for (const row of manifest.vars || []) {
    map.set(row[0], { type: row[1], value: row[2], missing: Boolean(row[3]) });
  }
  return map;
}
