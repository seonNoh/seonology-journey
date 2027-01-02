import { configDefaults, defineConfig } from 'vitest/config'
import { loadEnv, type Connect, type Plugin } from 'vite'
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

/** 공유 화면(`/s/{토큰}`)은 본 앱과 따로 만든 share.html이다. 운영에서는 nginx.conf가 같은 일을 한다 */
function serveSharePage(): Plugin {
  const rewrite: Connect.NextHandleFunction = (req, _res, next) => {
    if (req.url && /^\/s\/[^/?]/.test(req.url)) req.url = '/share.html'
    next()
  }
  return {
    name: 'journey:share-page',
    configureServer: (server) => void server.middlewares.use(rewrite),
    configurePreviewServer: (server) => void server.middlewares.use(rewrite),
  }
}

export default defineConfig({
  plugins: [react(), tailwindcss(), requireMapIdInBuild(), serveSharePage()],
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
    },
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
    // 소스맵은 이미지에 넣지 않는다
    sourcemap: false,
    chunkSizeWarningLimit: 140,
    rolldownOptions: {
      treeshake: {
        // `api/hooks.ts`는 영역별 파일을 모아 내보낸다. 부작용이 없다고 알려야 첫 화면이 쓰지 않는 media.ts가 빠진다
        moduleSideEffects: [
          { test: /\/src\/api\/(hooks|media|cards|settings|trips)\.ts$/, sideEffects: false },
        ],
      },
      output: {
        codeSplitting: {
          // 우선순위가 없으면 maps가 의존하는 React까지 가져가 모든 화면이 maps를 받는다
          groups: [
            { name: 'maps', test: /node_modules\/@vis\.gl/, priority: 1 },
            {
              name: 'react-vendor',
              test: /node_modules\/(react|react-dom|react-router|scheduler)\//,
              priority: 2,
            },
            // 묶지 않으면 화면이 쓰는 훅에 따라 조각이 갈라져 첫 화면의 크기가 달라진다
            {
              name: 'query',
              test: /node_modules\/@tanstack\/(react-query|query-core)\//,
              priority: 3,
            },
          ],
        },
      },
    },
  },
})
