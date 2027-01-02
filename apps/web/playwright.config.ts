import { defineConfig, devices } from '@playwright/test'

/** 기본 포트를 다른 프로세스가 쓰고 있으면 바꾼다. e2e/helpers.ts도 같은 변수를 읽는다 */
const API_PORT = process.env.E2E_API_PORT ?? '4010'
const APP_PORT = process.env.E2E_APP_PORT ?? '4173'
/** 여러 작업자가 같은 폴더에서 동시에 돌리면 빌드 결과가 겹친다. `dist-e2e/<이름>`으로 나누면 Git에서도 제외된다 */
const DIST = process.env.E2E_DIST ?? 'dist-e2e'
// Vite는 출력 폴더가 달라도 같은 설정의 동시 실행을 막는다. 폴더를 나눈 때에만 잠금을 끈다
const LOCK = process.env.E2E_DIST ? ' --bypass-lock' : ''
const API = `http://localhost:${API_PORT}`
const APP = `http://localhost:${APP_PORT}`

/**
 * e2e는 목 서버(Keycloak 프로토콜·API·WebSocket·사진 저장소)와 프로덕션 빌드를 띄워 실제 경로로 돌린다.
 * 같은 시험을 데스크톱(1440x900), 모바일(390x844), 펼친 접는 폰(840x900) 세 화면에서 순서대로 실행한다. 목 서버 상태가 하나라서 작업자는 1개다.
 */
export default defineConfig({
  testDir: './e2e',
  testMatch: '**/*.spec.ts',
  fullyParallel: false,
  workers: 1,
  retries: 0,
  // 한 시험이 여러 화면을 이어서 열고 스크린숏을 남긴다. 부하가 큰 기기에서는 2분 가까이 걸린다. 단언의 대기 시간은 expect가 정한다
  timeout: 180_000,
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
      name: 'fold',
      testIgnore: ['**/video-h264.spec.ts', '**/push-sw.spec.ts'],
      use: { ...devices['Pixel 7'], viewport: { width: 840, height: 900 } },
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
      env: { MOCK_PORT: API_PORT },
      timeout: 60_000,
    },
    {
      // 공유 화면은 본 앱의 빌드가 폴더를 비운 뒤에 더한다
      command: [
        `pnpm exec vite build --outDir ${DIST} --emptyOutDir${LOCK}`,
        `pnpm exec vite build --config vite.share.config.ts --outDir ${DIST}${LOCK}`,
        `pnpm exec vite preview --outDir ${DIST} --port ${APP_PORT}${LOCK}`,
      ].join(' && '),
      url: `${APP}/login`,
      reuseExistingServer: false,
      timeout: 180_000,
      env: {
        VITE_API_BASE: API,
        VITE_WS_BASE: `ws://localhost:${API_PORT}`,
        VITE_KEYCLOAK_URL: API,
        VITE_MAP_PROVIDER: 'mock',
      },
    },
  ],
})
