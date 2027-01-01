import { expect, test, type BrowserContext, type Page } from '@playwright/test'
import { requestLeaks, type SentRequest } from '../src/features/places/TimelineImport/requestLeaks'
import { buildTimeline, HOME, timelineFile, timelineLeaks } from './fixtures/timeline'
import {
  expectContractClean,
  expectVisitBatchesClean,
  login,
  MOCK,
  mockStats,
  resetMock,
  shot,
} from './helpers'

/** 지난 기록 가져오기. 집과 직장의 정보가 브라우저 밖으로 나가지 않는지 확인한다 */
test.beforeEach(async ({ request }) => {
  await resetMock(request)
})

type Hooked = { method: string; url: string; body: number[] }

/**
 * 지금부터 브라우저가 보내는 모든 요청과 WebSocket 메시지를 모은다. 화면을 열기 전에 부른다.
 * `fetch(new Request(…))`의 본문은 `postDataBuffer()`가 null이므로 페이지의 `fetch`에서도 본문을 받는다.
 */
async function record(context: BrowserContext, page: Page) {
  const sent: SentRequest[] = []
  const pending: Promise<unknown>[] = []
  await context.exposeBinding('__sentBody', (_source, r: Hooked) => {
    sent.push({ method: `FETCH ${r.method}`, url: r.url, headers: {}, body: Buffer.from(r.body) })
  })
  await context.addInitScript(() => {
    const original = window.fetch.bind(window)
    window.fetch = async (input, init) => {
      const request = new Request(input, init)
      if (!['GET', 'HEAD'].includes(request.method)) {
        const body = [...new Uint8Array(await request.clone().arrayBuffer())]
        const { __sentBody } = window as unknown as { __sentBody: (r: unknown) => Promise<void> }
        await __sentBody({ method: request.method, url: request.url, body })
      }
      return original(request)
    }
  })
  context.on('request', (r) => {
    const entry: SentRequest = {
      method: r.method(),
      url: r.url(),
      headers: r.headers(),
      body: r.postDataBuffer(),
    }
    sent.push(entry)
    // 쿠키와 브라우저가 붙인 헤더까지 본다
    pending.push(
      r
        .allHeaders()
        .then((h) => (entry.headers = h))
        .catch(() => {}),
    )
  })
  page.on('websocket', (ws) =>
    ws.on('framesent', ({ payload }) =>
      sent.push({ method: 'WS', url: ws.url(), headers: {}, body: Buffer.from(payload) }),
    ),
  )
  return {
    sent,
    leaks: async () => {
      await Promise.all(pending)
      return sent.flatMap((r) => requestLeaks(r, timelineLeaks))
    },
    /** 본문을 어느 쪽에서도 읽지 못한 변경 요청. 있으면 유출 0건을 믿을 수 없다 */
    unread: () =>
      sent
        .filter((r) => /^(POST|PUT|PATCH|DELETE)$/.test(r.method) && r.body === null)
        .filter((r) => !sent.some((x) => x.method === `FETCH ${r.method}` && x.url === r.url))
        .map((r) => `${r.method} ${r.url}`),
  }
}

const open = async (page: Page) => {
  await page.goto('/places/import')
  await expect(page.getByTestId('timeline-pick')).toBeEnabled()
}
const pickFile = (page: Page, fixture: ReturnType<typeof buildTimeline>) =>
  page.getByTestId('timeline-file').setInputFiles(timelineFile(fixture))
const noOverflow = async (page: Page, name: string) => {
  const over = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
  )
  expect(over, `${name} 가로 넘침(px)`).toBeLessThanOrEqual(0)
}

test('고른 연도의 방문만 보내고 집과 직장의 정보는 보내지 않는다', async ({
  page,
  context,
  request,
}) => {
  const logs: string[] = []
  page.on('console', (m) => logs.push(m.text()))
  page.on('pageerror', (e) => logs.push(e.message))
  // WebSocket은 연결할 때부터 지켜봐야 한다
  const network = await record(context, page)
  await login(page)
  await open(page)
  const before = network.sent.length

  const f = buildTimeline()
  await pickFile(page, f)
  await expect(page.getByTestId('timeline-years')).toBeVisible()
  expect((await mockStats(request)).visitBatches, '고르기 전에는 보내지 않는다').toEqual([])
  const chosen = f.expected.filter((v) => v.year === 2025)
  await page.getByTestId('timeline-year-2025').getByRole('switch').click()
  await page.getByTestId('timeline-send').click()
  const result = page.getByTestId('timeline-result')
  await expect(result).toContainText(`추가${chosen.length}건`)
  const skipped = Object.values(f.skipped).reduce((a, b) => a + b, 0)
  await expect(result).toContainText(`제외${skipped}건`)
  await page.waitForLoadState('networkidle')

  // 보낸 것이 기대한 방문과 같다
  const [raw, ...others] = await expectVisitBatchesClean(request)
  expect(others).toEqual([])
  const visits = JSON.parse(raw!).visits as Record<string, unknown>[]
  expect(
    visits.map((v) => [v.google_place_id, v.arrived_at, v.left_at, v.confidence, v.timezone]),
  ).toEqual(
    chosen.map((v) => [v.google_place_id, v.arrived_at, v.left_at, v.confidence, v.timezone]),
  )

  // 파일을 고른 뒤의 변경 요청은 방문 묶음 하나뿐이다
  const changes = network.sent
    .slice(before)
    .filter((r) => /^(POST|PUT|PATCH|DELETE)$/.test(r.method))
  expect(changes.map((r) => `${r.method} ${new URL(r.url).pathname}`)).toEqual([
    'POST /api/v1/visits:batch',
  ])
  expect(network.unread(), '본문을 읽지 못한 요청').toEqual([])
  const bodies = network.sent.filter(
    (r) => r.method === 'FETCH POST' && r.url.endsWith('/visits:batch'),
  )
  expect(bodies.map((r) => Buffer.from(r.body!).toString('utf8'))).toEqual([raw])
  expect(await network.leaks()).toEqual([])

  // 지도를 열지 않는다
  expect(network.sent.filter((r) => /maps\.(googleapis|gstatic)|google\.com/.test(r.url))).toEqual(
    [],
  )
  // 화면, 저장소, 콘솔에도 남기지 않는다
  const kept = await page.evaluate(() =>
    JSON.stringify([
      document.documentElement.outerHTML,
      { ...localStorage },
      { ...sessionStorage },
      location.href,
    ]),
  )
  expect(timelineLeaks(kept)).toEqual([])
  expect(timelineLeaks(logs.join('\n'))).toEqual([])
  await expectContractClean(request)

  // 집 좌표가 든 요청을 직접 보내면 같은 검사가 잡는다. 잡지 못하면 위의 0건은 뜻이 없다
  await page.evaluate(([url, body]) => fetch(url!, { method: 'POST', body }).catch(() => {}), [
    `${MOCK}/__mock/health`,
    JSON.stringify({ lat: HOME.lat }),
  ] as const)
  await expect.poll(async () => (await network.leaks()).length).toBeGreaterThan(0)
})

test('501건은 두 묶음으로 보내고, 다시 가져오면 모두 중복이다', async ({ page, request }) => {
  await login(page)
  await open(page)
  const f = buildTimeline({ normal: 497 })
  const run = async () => {
    await pickFile(page, f)
    await page.getByTestId('timeline-all').click()
    await page.getByTestId('timeline-send').click()
    await expect(page.getByTestId('timeline-result')).toBeVisible({ timeout: 60_000 })
  }
  await run()
  const result = page.getByTestId('timeline-result')
  await expect(result).toContainText('추가501건')
  await expect(result).toContainText(`중복${f.duplicates}건`)
  await run()
  await expect(result).toContainText('추가0건')
  await expect(result).toContainText(`중복${501 + f.duplicates}건`)

  const batches = (await expectVisitBatchesClean(request)).map((b) => JSON.parse(b).visits)
  expect(batches.map((v) => v.length)).toEqual([500, 1, 500, 1])
  const keys = (list: { dedup_key: string }[][]) => list.flat().map((v) => v.dedup_key)
  expect(keys(batches.slice(2))).toEqual(keys(batches.slice(0, 2)))
  expect(new Set(keys(batches.slice(0, 2))).size).toBe(501)
  await expectContractClean(request)
})

test('지원하지 않는 파일은 이유를 알리고 아무것도 보내지 않는다', async ({ page, request }) => {
  await login(page)
  await open(page)
  const choose = (text: string) =>
    page.getByTestId('timeline-file').setInputFiles({
      name: 'Timeline.json',
      mimeType: 'application/json',
      buffer: Buffer.from(text),
    })
  await choose('[{"startTime":"2026-01-01T00:00:00Z"}]')
  await expect(page.getByRole('alert')).toContainText('지원하지 않는 형식')
  await choose(`{"semanticSegments":[${HOME.lat}`)
  await expect(page.getByRole('alert')).toContainText('파일을 읽을 수 없습니다')
  expect(timelineLeaks(await page.content())).toEqual([])
  expect((await mockStats(request)).visitBatches).toEqual([])
  await expectContractClean(request)
})

for (const [lang, theme] of [
  ['ko', 'light'],
  ['ja', 'dark'],
] as const)
  test(`화면 ${lang}, ${theme}: 넘침, 오류, 다른 언어의 글자가 없다`, async ({
    page,
    request,
  }, info) => {
    const errors: string[] = []
    page.on('console', (m) => m.type() === 'error' && errors.push(m.text()))
    page.on('pageerror', (e) => errors.push(e.message))
    await page.addInitScript(
      ([l, t]) => {
        localStorage.setItem('journey:lang', l!)
        localStorage.setItem('journey:theme', t!)
      },
      [lang, theme],
    )
    await login(page)
    const check = async (name: string) => {
      await noOverflow(page, name)
      if (lang === 'ja')
        expect(await page.locator('#main-content').innerHTML()).not.toMatch(/[\uac00-\ud7af]/)
      await shot(page, info, `${theme}-timeline-${name}`, { fullPage: true })
    }
    await open(page)
    await expect(page.locator('html')).toHaveAttribute('data-theme', theme)
    await check('idle')
    await pickFile(page, buildTimeline())
    await page.getByTestId('timeline-all').click()
    await check('picked')
    await page.getByTestId('timeline-send').click()
    await expect(page.getByTestId('timeline-result')).toBeVisible()
    await check('done')
    expect(errors).toEqual([])
    await expectContractClean(request)
  })
