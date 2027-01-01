// 视觉基线专用构建：与生产构建分开，preview 入口不会进 dist/。
import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';

export default defineConfig({
  plugins: [svelte()],
  base: './',
  publicDir: false,
  build: {
    outDir: 'preview-dist',
    emptyOutDir: true,
    assetsDir: 'assets',
    rollupOptions: {
      input: 'preview/index.html'
    }
  }
});
