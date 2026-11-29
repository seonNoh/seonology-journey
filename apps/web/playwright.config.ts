import { defineConfig, devices } from '@playwright/test'

const API = 'http://localhost:4010'
const APP = 'http://localhost:4173'

/**
 * e2e는 목 서버(Keycloak 프로토콜·API·WebSocket·사진 저장소)와 프로덕션 빌드를 띄워 실제 경로로 돌린다.
 * 같은 시험을 데스크톱(1440x900)과 모바일(390x844) 두 화면에서 순서대로 실행한다. 목 서버 상태가 하나라서 작업자는 1개다.
 */
export default defineConfig({
  testDir: './e2e',
  testMatch: '**/*.spec.ts',
  fullyParallel: false,
  workers: 1,
  retries: 0,
  timeout: 60_000,
  expect: { timeout: 10_000 },
  forbidOnly: !!process.env.CI,
  reporter: [['list'], ['html', { open: 'never', outputFolder: 'playwright-report' }]],
  use: {
    baseURL: APP,
    locale: 'ko-KR',
    timezoneId: 'Asia/Seoul',
    geolocation: { latitude: 35.6905, longitude: 139.7019 },
    permissions: ['geolocation'],
    trace: 'retain-on-failure',
    launchOptions: {
      args: [
        '--use-gl=angle',
        '--use-angle=swiftshader',
        '--enable-unsafe-swiftshader',
        '--ignore-gpu-blocklist',
      ],
    },
  },
  projects: [
    {
      name: 'desktop',
      testIgnore: ['**/video-h264.spec.ts', '**/push-sw.spec.ts'],
      use: { ...devices['Desktop Chrome'], viewport: { width: 1440, height: 900 } },
    },
    {
      name: 'mobile',
      testIgnore: ['**/video-h264.spec.ts', '**/push-sw.spec.ts'],
      use: { ...devices['Pixel 7'], viewport: { width: 390, height: 844 } },
    },
    {
      // H.264 디코드(상용 코덱)와 서비스 워커의 알림 권한은 Playwright의 헤드리스 Chromium에서 시험할 수 없다.
      // 새 브라우저를 받지 않고 설치된 Google Chrome을 쓴다
      name: 'chrome',
      testMatch: ['**/video-h264.spec.ts', '**/push-sw.spec.ts'],
      use: {
        ...devices['Desktop Chrome'],
        channel: 'chrome',
        viewport: { width: 1440, height: 900 },
      },
    },
  ],
  webServer: [
    {
      command: 'pnpm mock:server',
      url: `${API}/__mock/health`,
      reuseExistingServer: false,
      env: { MOCK_PORT: '4010' },
      timeout: 60_000,
    },
    {
      command:
        'pnpm exec vite build --outDir dist-e2e --emptyOutDir && pnpm exec vite preview --outDir dist-e2e',
      url: `${APP}/login`,
      reuseExistingServer: false,
      timeout: 180_000,
      env: {
        VITE_API_BASE: API,
        VITE_WS_BASE: 'ws://localhost:4010',
        VITE_KEYCLOAK_URL: API,
        VITE_MAP_PROVIDER: 'mock',
      },
    },
  ],
})
