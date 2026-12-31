import { defineConfig, type ProxyOptions } from 'vite';
import solid from '@solidjs/vite-plugin';
import { sandboxControlMockPlugin } from './mock-plugin.ts';

const useMock = process.env.VITE_MOCK === '1';
const apiTarget = process.env.DEV_API_TARGET || 'http://localhost:8080';
const devUserLogin = process.env.DEV_USER_LOGIN || '';

function proxyEntry(): ProxyOptions {
  return {
    target: apiTarget,
    changeOrigin: true,
    headers: devUserLogin ? { 'Tailscale-User-Login': devUserLogin } : undefined,
  };
}

export default defineConfig({
  base: '/_control/',
  cacheDir: '.vite',
  plugins: [solid(), ...(useMock ? [sandboxControlMockPlugin()] : [])],
  server: {
    port: 5174,
    proxy: useMock
      ? undefined
      : {
          '/_control/api': proxyEntry(),
          '/_control/sandboxes': proxyEntry(),
          '/_control/checkpoints': proxyEntry(),
          '/_control/durable': proxyEntry(),
          '/_control/cronjobs': proxyEntry(),
          '/_control/github': proxyEntry(),
          '/_control/slack': proxyEntry(),
          '/_control/preview': proxyEntry(),
          '/preview': proxyEntry(),
          '/sw.js': proxyEntry(),
          '/manifest.json': proxyEntry(),
        },
  },
  build: {
    outDir: '../dist',
    emptyOutDir: false,
    target: 'es2022',
    sourcemap: false,
  },
  test: {
    environment: 'node',
  },
});
