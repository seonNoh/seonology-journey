import { mkdirSync } from 'node:fs'
import { resolve } from 'node:path'
import {
  expect,
  type APIRequestContext,
  type Locator,
  type Page,
  type TestInfo,
} from '@playwright/test'
import { timelineLeaks, visitBatchProblems } from './fixtures/timeline'

export const MOCK = `http://localhost:${process.env.E2E_API_PORT ?? 4010}`
export const APP = `http://localhost:${process.env.E2E_APP_PORT ?? 4173}`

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
    idempotency: { keyed: number; replayed: number; mismatched: number }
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
    /** `/ws/v1/sync`의 기록. 위의 값은 여행 방의 기록이다 */
    sync: {
      connections: number
      log: { deviceId: string | null; tokenId: string; at: number }[]
      closes: { code: number; at: number }[]
      subprotocols: string[][]
      signals: number[]
      rejected: number
    }
  }
  /** `/visits:batch`가 받은 본문의 원문. 받은 순서이며 거절한 요청도 들어 있다 */
  visitBatches: string[]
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
  /** 저장한 장소. `name`은 원어 이름이다 */
  places: { id: string; name: string; source: string; area: string | null }[]
  visits: {
    id: string
    place_id: string | null
    state: 'suggested' | 'confirmed' | 'rejected'
    source: string
    version: number
  }[]
  cards: { id: string; trip_id: string; title: string; category: string; version: number }[]
}

export async function mockIds(request: APIRequestContext): Promise<MockIds> {
  return (await request.get(`${MOCK}/__mock/ids`)).json()
}

/** 원어 이름으로 저장한 장소의 ID를 찾는다 */
export async function placeId(request: APIRequestContext, name: string): Promise<string> {
  const found = (await mockIds(request)).places.find((p) => p.name === name)
  expect(found, `예시 장소 「${name}」`).toBeTruthy()
  return found!.id
}

/** 추천의 상태. 적지 않은 항목은 그대로 두며 `resetMock`이 처음 값으로 되돌린다 */
export async function mockDiscover(
  request: APIRequestContext,
  state: {
    /** Google의 하루 한도를 넘긴 상태 */
    google_exhausted?: boolean
    /** 추천 결과가 모두 빈 상태 */
    empty?: boolean
    /** 지역 코드별 이틀 강설량(cm). 15 이상은 주의, 30 이상은 제외 */
    snow?: Record<string, number>
  },
): Promise<void> {
  const r = await request.post(`${MOCK}/__mock/discover`, { data: state })
  expect(r.ok(), await r.text()).toBeTruthy()
}

export async function ongoingTripId(request: APIRequestContext): Promise<string> {
  const ids = await mockIds(request)
  return ids.trips.find((t) => t.status === 'ongoing')!.id
}

/** 로그인 화면에서 지정 방식으로 로그인하고 오늘 화면이 뜰 때까지 기다린다 */
export async function login(page: Page, method: 'x509' | 'password' = 'x509'): Promise<void> {
  await page.goto('/')
  await expect(page.getByTestId('login-title')).toBeVisible()
  await page.getByTestId(method === 'x509' ? 'login-cert' : 'login-password').click()
  await expect(page.getByTestId('wordmark')).toBeVisible()
  await expect(page).toHaveURL(/\/$/)
  await expect(page.getByTestId('today-page')).toBeVisible()
}

/** 메뉴로 여행 목록을 연다 */
export async function openTrips(page: Page): Promise<void> {
  await page
    .getByRole('navigation', { name: '주 메뉴' })
    .getByRole('link', { name: '여행', exact: true })
    .click()
  await expect(page).toHaveURL(/\/trips$/)
}

/** 카드를 눌러 보기를 연 뒤 수정 양식을 연다 */
export async function editCard(page: Page, title: string): Promise<void> {
  await page.getByRole('button', { name: `카드 열기: ${title}` }).click()
  await expect(page.getByTestId('card-view')).toBeVisible()
  await page.getByTestId('card-edit').click()
  await expect(page.getByTestId('card-form')).toBeVisible()
}

/**
 * 카드를 일차 칸에 끌어 놓는다. 포인터는 사용자가 닿을 수 있는 화면 안에서만 움직인다.
 * 칸이 스트립 밖에 가려져 있으면 그쪽 끝에 머물러 스트립을 스크롤하고, 칸이 다 보이면 가운데로 옮겨 놓는다.
 */
export async function dragToDay(page: Page, handle: Locator, dayTestId: string): Promise<void> {
  const chip = page.getByTestId(dayTestId)
  const strip = chip.locator('..')
  const box = async (l: Locator) => (await l.boundingBox())!
  /** 가려진 방향: 왼쪽 -1, 오른쪽 1, 다 보이면 0 */
  const hiddenSide = async () => {
    const c = await box(chip)
    const s = await box(strip)
    if (c.x < s.x) return -1
    return c.x + c.width > s.x + s.width ? 1 : 0
  }

  const from = await box(handle)
  const x = from.x + from.width / 2
  const y = from.y + from.height / 2
  await page.mouse.move(x, y)
  await page.mouse.down()
  await page.mouse.move(x - 12, y - 12, { steps: 4 })

  const side = await hiddenSide()
  if (side !== 0) {
    const s = await box(strip)
    const edge = side < 0 ? s.x + 4 : s.x + s.width - 4
    await page.mouse.move(edge, s.y + s.height / 2, { steps: 12 })
    await expect.poll(hiddenSide, { intervals: [20] }).toBe(0)
    // 가장자리를 벗어나 스크롤을 멈춘 뒤 칸의 위치를 잰다
    await page.mouse.move(s.x + s.width / 2, s.y + s.height / 2, { steps: 4 })
  }
  const to = await box(chip)
  await page.mouse.move(to.x + to.width / 2, to.y + to.height / 2, { steps: 12 })
  await expect(chip).toHaveAttribute('data-over', 'true')
  await page.mouse.up()
}

/** 모든 시험의 끝에서 목 서버가 정의와 어긋난 요청·응답·이벤트를 기록하지 않았는지 확인한다 */
export async function expectContractClean(request: APIRequestContext): Promise<void> {
  const s = await mockStats(request)
  expect(s.api.validationFailures, '요청·응답이 OpenAPI 정의와 일치해야 한다').toEqual([])
  expect(s.ws.invalidOutgoing).toEqual([])
  expect(s.ws.invalidIncoming).toEqual([])
  expect(s.oidc.pkceFailures).toBe(0)
}

/** 타임라인 가져오기가 보낸 본문에 허용하지 않은 필드와 집, 직장, 구역의 정보가 없는지 확인한다 */
export async function expectVisitBatchesClean(request: APIRequestContext): Promise<string[]> {
  const { visitBatches } = await mockStats(request)
  // 하나도 받지 못했으면 검사한 것이 없다
  expect(visitBatches.length, '받은 묶음의 수').toBeGreaterThan(0)
  expect(visitBatches.flatMap(visitBatchProblems)).toEqual([])
  expect(visitBatches.flatMap(timelineLeaks)).toEqual([])
  return visitBatches
}

/** 시험용 PNG(밝은 하늘색 단색 블록). 크기는 작게 유지한다 */
export { scenePng, sha256Hex } from './mock-server/png'
