import { defineConfig } from 'vite';
import vue from '@vitejs/plugin-vue';
import tailwindcss from '@tailwindcss/vite';

export default defineConfig({
  plugins: [vue(), tailwindcss()],
  resolve: {
    alias: [
      {
        // @xterm/xterm@6.0.0 ESM (lib/xterm.mjs) contains unused enum init `let r; ... (r ||= {})`
        // in requestMode(), which Rollup strips `let r;` from and emits invalid `(void 0 || (i = {}))`
        // in strict mode, crashing on DECRQM (ESC[?Ps$p). Alias exact package entry to CJS build.
        find: /^@xterm\/xterm$/,
        replacement: '@xterm/xterm/lib/xterm.js',
      },
    ],
  },
  server: {
    host: '127.0.0.1',
    port: 5173,
    proxy: {
      '/api': {
        target: 'http://127.0.0.1:8787',
        changeOrigin: true,
      },
    },
  },
});
