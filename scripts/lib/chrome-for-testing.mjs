// 获取固定版本的 Chrome for Testing。
//
// 为什么需要固定版本：像素基线要在 CI 和本地可比，就必须让两边用同一个渲染器。
// GitHub runner 上的 Chrome 版本会随时间变化，直接用会导致门禁无故变红。
// Chrome for Testing 提供版本固定的构建，下载一次即可复用。
import { spawn } from 'node:child_process';
import { mkdirSync, existsSync, createWriteStream, rmSync } from 'node:fs';
import { readFile } from 'node:fs/promises';
import { join } from 'node:path';
import { tmpdir } from 'node:os';

export const CHROME_VERSION = '159.0.8154.112';

const PLATFORM_MAP = {
  'darwin-arm64': 'mac-arm64',
  'darwin-x64': 'mac-x64',
  'linux64': 'linux64',
  'win32-x64': 'win64'
};

export function platformKey() {
  const arch = process.arch === 'x64' ? 'x64' : 'arm64';
  if (process.platform === 'darwin') return 'darwin-' + arch;
  if (process.platform === 'win32') return 'win32-' + arch;
  return 'linux64';
}

function binaryPath(root) {
  switch (process.platform) {
    case 'darwin':
      return join(root, 'chrome-mac-' + (process.arch === 'arm64' ? 'arm64' : 'x64'), 'Google Chrome for Testing.app', 'Contents', 'MacOS', 'Google Chrome for Testing');
    case 'win32':
      return join(root, 'chrome-win' + (process.arch === 'arm64' ? '-arm64' : ''), 'chrome.exe');
    default:
      return join(root, 'chrome-' + (process.arch === 'arm64' ? 'linux64' : 'linux64'), 'chrome');
  }
}

// 已下载过就直接用；没有则下载解压。
export async function ensureChrome({ version = CHROME_VERSION, cacheDir } = {}) {
  const root = cacheDir || join(tmpdir(), 'pg-cft-' + version);
  const bin = binaryPath(root);
  if (existsSync(bin)) return bin;

  const platform = PLATFORM_MAP[platformKey()];
  if (!platform) throw new Error('不支持的平台：' + platformKey());
  const url = `https://storage.googleapis.com/chrome-for-testing-public/${version}/${platform}/chrome-${platform}.zip`;
  const zip = join(tmpdir(), 'pg-cft-' + version + '.zip');

  mkdirSync(root, { recursive: true });
  await download(url, zip);
  await unzip(zip, root);
  if (!existsSync(bin)) throw new Error('Chrome for Testing 解压后找不到可执行文件：' + bin);
  return bin;
}

function download(url, dest) {
  return new Promise((resolve, reject) => {
    const child = spawn('curl', ['-sSL', '--max-time', '600', '-o', dest, url], { stdio: 'inherit' });
    child.on('error', reject);
    child.on('exit', (code) => (code === 0 ? resolve() : reject(new Error('下载 Chrome 失败，退出码 ' + code))));
  });
}

// 用系统自带的 ditto（macOS）或 unzip 解压；都不在就退回到 JS 实现。
function unzip(zip, dest) {
  return new Promise((resolve, reject) => {
    const hasDitto = process.platform === 'darwin';
    const cmd = hasDitto ? 'ditto' : 'unzip';
    const args = hasDitto ? ['-x', '-k', zip, dest] : ['-q', '-o', zip, '-d', dest];
    const child = spawn(cmd, args, { stdio: 'inherit' });
    child.on('error', reject);
    child.on('exit', (code) => (code === 0 ? resolve() : reject(new Error('解压失败，退出码 ' + code))));
  });
}
