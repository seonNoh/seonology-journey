import { mkdirSync } from 'node:fs'
import { resolve } from 'node:path'
import { expect, type APIRequestContext, type Page, type TestInfo } from '@playwright/test'

export const MOCK = 'http://localhost:4010'

const SHOT_DIR = process.env.W1_SHOTS_DIR ?? resolve(import.meta.dirname, '../test-results/shots')
mkdirSync(SHOT_DIR, { recursive: true })

/** 스크린숏 저장: `<프로젝트>-<이름>.png` */
export async function shot(
  page: Page,
  info: TestInfo,
  name: string,
  opts: { fullPage?: boolean } = {},
): Promise<void> {
  await page.waitForTimeout(250)
  await page.screenshot({
    path: resolve(SHOT_DIR, `${info.project.name}-${name}.png`),
    fullPage: opts.fullPage ?? false,
    animations: 'disabled',
  })
}

export async function resetMock(request: APIRequestContext): Promise<void> {
  const r = await request.post(`${MOCK}/__mock/reset`)
  expect(r.ok()).toBeTruthy()
}

export async function mockConfig(
  request: APIRequestContext,
  cfg: { accessTtlSec?: number; loginUser?: string; partnerBattery?: number | null },
): Promise<void> {
  const r = await request.post(`${MOCK}/__mock/config`, { data: cfg })
  expect(r.ok()).toBeTruthy()
}

export interface MockStats {
  oidc: {
    authRequests: {
      idpHint: string | null
      codeChallengeMethod: string | null
      prompt: string | null
      responseType: string | null
      user: string
    }[]
    grants: { authorization_code: number; refresh_token: number }
    rejectedRefresh: number
    pkceFailures: number
    logouts: number
  }
  api: {
    requests: number
    validationFailures: string[]
    calendarConnectBodies: Record<string, unknown>[]
    unauthorized: number
  }
  ws: {
    log: { deviceId: string | null; tokenId: string; at: number }[]
    closes: { code: number; at: number }[]
    locations: Record<string, unknown>[]
    connections: number
    subprotocols: string[][]
    locationsReceived: number
    invalidOutgoing: string[]
    invalidIncoming: string[]
  }
  uploads: {
    mediaId: string
    kind: 'media' | 'poster'
    sha256Matches: boolean
    size: number
    mime?: string
    width?: number
    height?: number
  }[]
  pushDevices: Record<string, unknown>[]
  retriedJobs: string[]
  counts: { trips: number; cards: number; media: number }
}

export async function mockStats(request: APIRequestContext): Promise<MockStats> {
  return (await request.get(`${MOCK}/__mock/stats`)).json()
}

export interface MockIds {
  vapidPublicKey: string
  highlights: Record<string, string[]>
  trips: {
    id: string
    title: string
    status: string
    countries: string[]
    timezone: string
  }[]
  cards: { id: string; trip_id: string; title: string; category: string; version: number }[]
}

export async function mockIds(request: APIRequestContext): Promise<MockIds> {
  return (await request.get(`${MOCK}/__mock/ids`)).json()
}

export async function ongoingTripId(request: APIRequestContext): Promise<string> {
  const ids = await mockIds(request)
  return ids.trips.find((t) => t.status === 'ongoing')!.id
}

/** 로그인 화면에서 지정 방식으로 로그인하고 홈이 뜰 때까지 기다린다 */
export async function login(page: Page, method: 'x509' | 'password' = 'x509'): Promise<void> {
  await page.goto('/')
  await expect(page.getByTestId('login-title')).toBeVisible()
  await page.getByTestId(method === 'x509' ? 'login-cert' : 'login-password').click()
  await expect(page.getByTestId('wordmark')).toBeVisible()
  await expect(page).toHaveURL(/\/$/)
}

/** 모든 시험의 끝에서 목 서버가 정의와 어긋난 요청·응답·이벤트를 기록하지 않았는지 확인한다 */
export async function expectContractClean(request: APIRequestContext): Promise<void> {
  const s = await mockStats(request)
  expect(s.api.validationFailures, '요청·응답이 OpenAPI 정의와 일치해야 한다').toEqual([])
  expect(s.ws.invalidOutgoing).toEqual([])
  expect(s.ws.invalidIncoming).toEqual([])
  expect(s.oidc.pkceFailures).toBe(0)
}

/** 시험용 PNG(밝은 하늘색 단색 블록). 크기는 작게 유지한다 */
export { scenePng, sha256Hex } from './mock-server/png'
