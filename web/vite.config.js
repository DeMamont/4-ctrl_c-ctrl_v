import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

// The dashboard is served by greenci-web from a Go file server, not by Vite in
// production: assets are relative to the server root and there is no hash
// routing, so no base path or build-time API host is needed.
//
// `npm run dev` proxies /api to a running `make web` server, so the React dev
// server and the real pipeline can be used together.
const apiPort = process.env.GREENCI_API_PORT || '8080';

export default defineConfig({
  plugins: [react()],
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    assetsDir: 'assets',
    sourcemap: false,
  },
  server: {
    port: 5173,
    proxy: {
      '/api': {
        target: `http://127.0.0.1:${apiPort}`,
        changeOrigin: false,
      },
    },
  },
});
