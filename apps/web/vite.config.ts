import { configDefaults, defineConfig } from 'vitest/config'
import { loadEnv, type Plugin } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import { fileURLToPath } from 'node:url'

/**
 * 운영 빌드는 Google 지도 ID(`VITE_GOOGLE_MAPS_MAP_ID`)가 있어야 한다.
 * 비어 있을 때 개발용 `DEMO_MAP_ID`로 대체하는 것은 개발 서버에서만 허용한다.
 * 시험용 지도(`VITE_MAP_PROVIDER=mock`) 빌드는 Google 지도를 쓰지 않으므로 검사하지 않는다.
 */
function requireMapIdInBuild(): Plugin {
  return {
    name: 'journey:require-map-id',
    configResolved(config) {
      if (config.command !== 'build') return
      const env = loadEnv(config.mode, config.envDir || config.root, 'VITE_')
      if (env.VITE_MAP_PROVIDER === 'mock') return
      if (!env.VITE_GOOGLE_MAPS_MAP_ID) {
        throw new Error(
          'VITE_GOOGLE_MAPS_MAP_ID가 비어 있습니다. 운영 빌드는 Google Cloud 지도 ID가 필요합니다(개발 서버만 DEMO_MAP_ID를 씁니다).',
        )
      }
    },
  }
}

export default defineConfig({
  plugins: [react(), tailwindcss(), requireMapIdInBuild()],
  resolve: {
    alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) },
  },
  server: { port: 5173, strictPort: true },
  preview: { port: 4173, strictPort: true },
  test: {
    globals: true,
    environment: 'jsdom',
    setupFiles: ['./src/test/setup.ts'],
    include: ['src/**/*.test.{ts,tsx}'],
    exclude: [...configDefaults.exclude, 'e2e/**'],
    css: false,
  },
  build: {
    outDir: 'dist',
    sourcemap: true,
    chunkSizeWarningLimit: 1100,
    rolldownOptions: {
      output: {
        codeSplitting: {
          groups: [
            { name: 'maps', test: /node_modules\/@vis\.gl/ },
            {
              name: 'react-vendor',
              test: /node_modules\/(react|react-dom|react-router|scheduler)\//,
            },
          ],
        },
      },
    },
  },
})
