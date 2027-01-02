import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import { existsSync, readdirSync, rmSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const projectDir = dirname(fileURLToPath(import.meta.url));
const distDir = resolve(projectDir, 'dist');

// 构建前清掉 dist 里的陈旧产物。
//
// 为什么需要：前端产物的文件名带内容哈希（index-<hash>.js/css），每次构建都换名字，
// 新的写进去、旧的不删，于是旧的那份会一直躺在 dist/assets 里。desktop/main.go 用
// //go:embed all:frontend/dist 把整个 dist 嵌进二进制，于是历史上每一次构建的旧产物
// 都会被一起塞进 App —— 运行时没人加载它们，却实打实地撑大二进制，还留着早已删掉的文案。
//
// 为什么不用 vite 的 emptyOutDir：那个开关会把 dist 整个清空，包括版本控制的
// dist/.gitkeep。而 .gitkeep 是 desktop 模块 go:embed 的唯一文件来源 —— 全新 clone 时
// dist 里只有它，删掉后 cd desktop && go test 会直接报 "no matching files"。
// 自己清、且放过 .gitkeep，既能清掉陈旧产物，又不会让 .gitkeep 随构建失败而消失。
function cleanStaleDist() {
  return {
    name: 'clean-stale-dist',
    apply: 'build',
    buildStart() {
      if (!existsSync(distDir)) return;
      for (const entry of readdirSync(distDir, { withFileTypes: true })) {
        if (entry.name === '.gitkeep') continue;
        rmSync(join(distDir, entry.name), { recursive: true, force: true });
      }
    }
  };
}

export default defineConfig({
  plugins: [cleanStaleDist(), svelte()],
  base: './',
  publicDir: false,
  build: {
    outDir: 'dist',
    emptyOutDir: false,
    assetsDir: 'assets',
    rollupOptions: {
      input: 'index.html'
    }
  }
});
