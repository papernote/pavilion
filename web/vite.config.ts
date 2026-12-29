import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vitest/config'
import { serviceWorker } from './build/serviceWorker.ts'

const apiServer = process.env.PAVILION_DEV_SERVER ?? 'https://localhost:8443'
const { PAVILION_TLS_CERT: cert, PAVILION_TLS_KEY: key } = process.env

export default defineConfig({
  plugins: [react(), serviceWorker()],
  resolve: {
    alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) },
  },
  server: {
    https: cert && key ? { cert: readFileSync(cert), key: readFileSync(key) } : undefined,
    // The test vectors live outside this folder; nothing else of the repository is served.
    fs: { allow: ['.', '../protocol'] },
    proxy: {
      '/api': {
        target: apiServer,
        changeOrigin: true,
        // The server rejects writes whose Origin differs from its public URL.
        headers: { origin: apiServer },
        secure: false,
      },
    },
  },
  build: {
    outDir: '../server/internal/web/dist',
    emptyOutDir: true,
    // Data URLs would be blocked by the CSP.
    assetsInlineLimit: 0,
    rolldownOptions: {
      output: {
        codeSplitting: {
          groups: [
            { name: 'react', test: /node_modules[\\/](react|react-dom|react-router|scheduler)[\\/]/ },
          ],
        },
      },
    },
  },
  test: {
    environment: 'jsdom',
    setupFiles: './src/test/setup.ts',
    restoreMocks: true,
    testTimeout: 30_000,
  },
})
