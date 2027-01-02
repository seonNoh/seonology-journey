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
import { publicShareProblems } from './mock-server/check'
import { jwt, uuidv7 } from './mock-server/util'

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
    /** 로그인 없는 경로에 `Authorization`을 보낸 요청의 수 */
    publicWithAuth: number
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
    /** 원본은 `media`이다 */
    kind: 'media' | 'poster' | 'playback' | 'preview' | 'motion'
    /** `/uploads`로 올린 파일에만 있다 */
    uploadId?: string
    sha256Matches: boolean
    size: number
    mime?: string
    width?: number
    height?: number
  }[]
  /** `/uploads`의 조각별 수신 횟수. 완료하거나 취소한 뒤에도 남는다 */
  parts: {
    uploadId: string
    mediaId: string
    role: string
    number: number
    received: number
    rejected: number
  }[]
  /** `DELETE /uploads/{id}`를 받은 업로드 번호 */
  aborted: string[]
  /** 서버 zip을 내려받은 기록 */
  downloads: { file_name: string; names: string[]; completed: boolean }[]
  /** 만들어 둔 예시 그림의 수. 사진 수와 관계없이 몇십 장이어야 한다 */
  imageCache: number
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

// ───────── 사진과 동영상(5단계) ─────────

async function control<T>(request: APIRequestContext, path: string, data: object): Promise<T> {
  const r = await request.post(`${MOCK}/__mock/${path}`, { data })
  expect(r.ok(), await r.text()).toBeTruthy()
  return r.json()
}

/** 화면을 거치지 않고 목 API를 부른다. 앨범이나 공유 링크를 미리 만들 때 쓴다. `path`는 `/api/v1` 뒤의 경로이다 */
export async function mockApi<T = any>(
  request: APIRequestContext,
  method: 'GET' | 'POST' | 'PATCH' | 'PUT' | 'DELETE',
  path: string,
  data?: object,
  user: 'seon' | 'kkogu' = 'seon',
): Promise<T> {
  const token = jwt({ preferred_username: user, exp: Math.floor(Date.now() / 1000) + 600 })
  const r = await request.fetch(`${MOCK}/api/v1${path}`, {
    method,
    data,
    headers: {
      Authorization: `Bearer ${token}`,
      // 실제 웹 앱처럼 보내야 공유 링크가 앱의 주소로 만들어진다
      Origin: APP,
      ...(method === 'GET' ? {} : { 'Idempotency-Key': uuidv7() }),
    },
  })
  const text = await r.text()
  expect(r.ok(), `${method} ${path}: ${text}`).toBeTruthy()
  return (text ? JSON.parse(text) : undefined) as T
}

export interface MediaSeed {
  count: number
  videos: number
  first: string
  last: string
  /** 사진이 있는 날짜와 장수. 오래된 날짜부터이다 */
  dates: { date: string; count: number }[]
}

/** 사진을 여러 장 만든다. 기본은 2024-01-01부터 250일에 5,000장이며 여행이 없다. 같은 옵션이면 결과가 항상 같다 */
export const seedMedia = (
  request: APIRequestContext,
  options: { count?: number; days?: number; start?: string; tripId?: string } = {},
): Promise<MediaSeed> => control(request, 'media-seed', options)

/** 조각 전송의 실패와 지연. 적지 않은 항목은 그대로 두며 `resetMock`이 처음 값으로 되돌린다 */
export const mockUploads = (
  request: APIRequestContext,
  state: {
    /** 조각마다 응답을 늦추는 시간 */
    delayMs?: number
    /** 완료한 뒤 썸네일이 생길 때까지의 시간 */
    processMs?: number
    /** 이 번호의 조각을 `times`번 실패시킨다. `status`가 0이면 연결을 끊는다 */
    failPart?: { number: number; status?: number; times?: number } | null
    /** 이 번호의 조각을 받는 순간 앞서 서명한 주소를 모두 403으로 만든다 */
    expireAtPart?: number | null
    /** 앞서 서명한 주소를 바로 403으로 만든다 */
    expire?: true
    /** 다음 요청 `times`건을 거절한다. 409는 create와 complete에만 있다 */
    reject?: {
      op: 'create' | 'get' | 'sign' | 'complete' | 'abort'
      status: 409 | 429 | 503
      times?: number
    } | null
  },
): Promise<unknown> => control(request, 'uploads', state)

/** 공유 링크를 만료시킨다. 번호가 없으면 모두 만료시킨다 */
export const expireShares = (request: APIRequestContext, id?: string): Promise<unknown> =>
  control(request, 'share-expire', id ? { id } : {})

/** 공유 화면이 이미 받은 사진 주소만 403으로 만든다. 링크는 그대로 유효하다 */
export const expireShareUrls = (request: APIRequestContext): Promise<unknown> =>
  control(request, 'share-expire', { urls: true })

/** 공유 화면과 서버 zip이 429를 돌려주기 전까지 받을 요청 수. null이면 제한을 없앤다 */
export const limitPublic = (
  request: APIRequestContext,
  remaining: number | null,
): Promise<unknown> => control(request, 'share-limit', { remaining })

/** 서버 zip을 나누는 크기를 바꾸거나 이미 만든 주소를 만료시킨다 */
export const mockDownloads = (
  request: APIRequestContext,
  state: { maxBytes?: number; expire?: true },
): Promise<unknown> => control(request, 'downloads', state)

/** 이미 받은 조각이 다시 오지 않았고 받은 파일의 SHA-256이 모두 맞는지 확인한다 */
export async function expectNoPartResent(request: APIRequestContext): Promise<MockStats['parts']> {
  const { parts, uploads } = await mockStats(request)
  expect(parts.length, '받은 조각의 수').toBeGreaterThan(0)
  expect(parts.filter((p) => p.received > 1)).toEqual([])
  expect(uploads.filter((u) => !u.sha256Matches)).toEqual([])
  return parts
}

/** 공유 응답의 원문에 허용하지 않은 필드와 `secrets`가 없고, 로그인 토큰을 보내지 않았는지 확인한다 */
export async function expectShareClean(
  request: APIRequestContext,
  text: string,
  secrets: string[] = [],
): Promise<void> {
  expect(publicShareProblems(text, secrets)).toEqual([])
  expect((await mockStats(request)).api.publicWithAuth).toBe(0)
}

export { readZip } from './mock-server/check'

/** 시험용 PNG(밝은 하늘색 단색 블록). 크기는 작게 유지한다 */
export { scenePng, sha256Hex } from './mock-server/png'
