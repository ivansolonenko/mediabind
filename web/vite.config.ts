import { fileURLToPath } from 'node:url';
import { defineConfig } from 'vite';
import vue from '@vitejs/plugin-vue';

export default defineConfig(({ mode }) => ({
  // The demo is served from a sub-path on GitHub Pages; DEMO_BASE names it.
  base: mode === 'demo' ? `${process.env.DEMO_BASE ?? ''}/` : '/',
  plugins: [vue()],
  resolve: {
    alias: { '@icons': fileURLToPath(new URL('./node_modules/bootstrap-icons/icons', import.meta.url)) },
  },
  build: {
    outDir: mode === 'demo' ? 'dist-demo' : 'dist',
    // Keeps every asset a file of its own, so the Content Security Policy stays simple.
    assetsInlineLimit: 0,
    modulePreload: { polyfill: false },
  },
  server: {
    // Host is left as it is, so the server's cross-site check sees a matching Origin.
    proxy: { '/api': { target: 'http://localhost:8080', changeOrigin: false } },
  },
}));
