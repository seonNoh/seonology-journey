import { expect, test, type APIRequestContext, type Page } from '@playwright/test'
import {
  expectContractClean,
  login,
  mockApi,
  mockStats,
  MOCK,
  ongoingTripId,
  resetMock,
  seedMedia,
  shot,
} from './helpers'

// 공통 설정의 WebGL 흉내는 Google 지도용이다. 여기서는 시험용 지도만 쓴다
test.use({ launchOptions: { args: ['--disable-gpu'] } })

test.beforeEach(async ({ request }) => {
  await resetMock(request)
})

function watchErrors(page: Page): string[] {
  const errors: string[] = []
  page.on('console', (m) => m.type() === 'error' && errors.push(`console: ${m.text()}`))
  page.on('pageerror', (e) => errors.push(`page: ${e.message}`))
  page.on('response', (r) => r.status() >= 400 && errors.push(`${r.status()} ${r.url()}`))
  return errors
}

/** 격자가 사진을 읽은 날짜. 요청한 순서이다 */
function watchDates(page: Page): string[] {
  const dates: string[] = []
  page.on('request', (r) => {
    const url = new URL(r.url())
    if (url.origin === MOCK && url.pathname === '/api/v1/media' && url.searchParams.has('from'))
      dates.push(url.searchParams.get('from')!)
  })
  return dates
}

async function watchLongTasks(page: Page): Promise<void> {
  await page.addInitScript(() => {
    const w = window as unknown as { __longTasks: number[] }
    w.__longTasks = []
    new PerformanceObserver((l) =>
      l.getEntries().forEach((e) => w.__longTasks.push(Math.round(e.duration))),
    ).observe({ type: 'longtask', buffered: true })
  })
}
/** 지금까지 쌓인 50ms 넘는 작업을 꺼내고 비운다 */
const takeLongTasks = (page: Page) =>
  page.evaluate(() => {
    const all = (window as unknown as { __longTasks: number[] }).__longTasks.splice(0)
    return { count: all.length, max: Math.max(0, ...all), sum: all.reduce((a, b) => a + b, 0) }
  })

const tiles = (page: Page) => page.getByTestId('photo-item')

async function domCounts(page: Page) {
  return page.evaluate(() => ({
    tiles: document.querySelectorAll('[data-testid="photo-item"]').length,
    placeholders: document.querySelectorAll('[data-testid="photo-placeholder"]').length,
    images: document.querySelectorAll('[data-testid="day-grid"] img').length,
    nodes: document.querySelectorAll('*').length,
  }))
}

/** 화면 5개 분량(보이는 화면과 위아래 2개씩)에 들어갈 수 있는 칸의 수. 양 끝에서 잘린 줄을 더한다 */
const tileLimit = (page: Page) =>
  page.evaluate(() => {
    const grid = document.querySelector('[data-testid="day-grid"]')!
    const cols = innerWidth >= 1024 ? 6 : innerWidth >= 640 ? 4 : 3
    return (Math.ceil((innerHeight * 5) / (grid.clientWidth / cols)) + 2) * cols
  })

/** 화면에 보이는 칸이 모두 사진으로 채워질 때까지 기다린다 */
async function settled(page: Page): Promise<void> {
  await expect(page.getByTestId('photo-placeholder')).toHaveCount(0)
  await expect(tiles(page).first()).toBeAttached()
}

async function noOverflow(page: Page, name: string): Promise<void> {
  const over = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
  )
  expect(over, `${name} 가로 넘침(px)`).toBeLessThanOrEqual(0)
}

async function openSeeded(page: Page, request: APIRequestContext) {
  const seed = await seedMedia(request)
  await login(page)
  await page.goto('/gallery')
  await settled(page)
  return seed
}

test('5,000장: 끝까지 스크롤해도 화면 크기만큼만 그리고, 모든 날짜를 한 번씩만 읽는다', async ({
  page,
  request,
}, info) => {
  const errors = watchErrors(page)
  const dates = watchDates(page)
  await watchLongTasks(page)
  const seed = await openSeeded(page, request)
  const limit = await tileLimit(page)
  const total = Number(await page.getByTestId('day-grid').getAttribute('data-total'))
  expect(total).toBeGreaterThanOrEqual(seed.count)
  const opening = await takeLongTasks(page)

  // 한 화면씩 내려간다. 기다리지 않고 프레임마다 옮겨도 그린 칸의 수는 늘지 않아야 한다
  const scroll = await page.evaluate(async () => {
    let max = 0
    let steps = 0
    const end = () => document.documentElement.scrollHeight - innerHeight
    while (scrollY < end() - 1) {
      scrollBy(0, innerHeight / 5)
      await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)))
      steps++
      max = Math.max(
        max,
        document.querySelectorAll('[data-testid="photo-item"],[data-testid="photo-placeholder"]')
          .length,
      )
    }
    return { max, steps }
  })
  await settled(page)
  const long = await takeLongTasks(page)
  const dom = await domCounts(page)
  info.annotations.push({
    type: '측정',
    description: JSON.stringify({ total, limit, scroll, dom, opening, long }),
  })
  console.log(
    `[측정] ${info.project.name} 끝까지`,
    JSON.stringify({ total, limit, ...scroll, dom, opening, long, requests: dates.length }),
  )
  expect(scroll.max).toBeLessThanOrEqual(limit)
  expect(dom.images).toBeLessThanOrEqual(limit)
  // 천천히 내려가면 모든 날짜를 읽되 같은 날짜를 두 번 읽지 않는다
  expect(new Set(dates).size).toBe(dates.length)
  expect(seed.dates.filter((d) => !dates.includes(d.date))).toEqual([])
  // 마지막 사진이 실제로 보인다
  await expect(page.locator(`[data-media-id="${seed.first}"]`)).toBeInViewport()
  await shot(page, info, 'gallery-5000-end')
  expect(errors).toEqual([])
  await expectContractClean(request)
})

test('5,000장: 빠른 스크롤 막대로 옮기면 지나간 날짜를 읽지 않는다', async ({
  page,
  request,
}, info) => {
  const errors = watchErrors(page)
  const dates = watchDates(page)
  await watchLongTasks(page)
  const seed = await openSeeded(page, request)
  await takeLongTasks(page)
  const before = dates.length

  const bar = (await page.getByTestId('date-scrubber').boundingBox())!
  const thumb = (await page.getByTestId('scrubber-thumb').boundingBox())!
  const x = bar.x + bar.width - 4
  await page.mouse.move(x, thumb.y + thumb.height / 2)
  await page.mouse.down()
  await page.mouse.move(x, bar.y + bar.height / 2, { steps: 30 })
  await expect(page.getByTestId('scrubber-date')).toBeVisible()
  await shot(page, info, 'gallery-scrubbing')
  // 끄는 동안에는 하나도 읽지 않는다
  await page.waitForTimeout(300)
  expect(dates.slice(before)).toEqual([])
  await page.mouse.up()
  await settled(page)
  const drag = dates.slice(before)

  const shown = await page
    .getByTestId('photo-group')
    .evaluateAll((l) => l.map((e) => (e as HTMLElement).dataset.date!))
  // 읽은 날짜는 지금 그린 날짜뿐이다
  expect(drag.length).toBeGreaterThan(0)
  expect([...drag].sort()).toEqual([...shown].sort())
  const order = seed.dates.map((d) => d.date).reverse()
  const first = order.indexOf(shown[0]!)
  expect(first).toBeGreaterThan(order.length * 0.3)
  expect(first).toBeLessThan(order.length * 0.7)
  const dom = await domCounts(page)
  const limit = await tileLimit(page)
  expect(dom.images).toBeLessThanOrEqual(limit)

  // 막대를 누르면 그 자리로 바로 간다
  const clicked = dates.length
  await page.mouse.click(x, bar.y + bar.height * 0.9)
  await expect.poll(() => dates.length).toBeGreaterThan(clicked)
  await settled(page)
  const jump = dates.slice(clicked)
  const skipped = order.slice(order.indexOf(shown.at(-1)!) + 1, order.indexOf(jump.sort().at(-1)!))
  expect(skipped.length).toBeGreaterThan(20)
  expect(skipped.filter((d) => dates.includes(d))).toEqual([])
  const long = await takeLongTasks(page)
  console.log(
    `[측정] ${info.project.name} 막대`,
    JSON.stringify({
      drag: drag.length,
      jump: jump.length,
      skipped: skipped.length,
      dom,
      limit,
      long,
    }),
  )

  // 키보드로도 옮긴다
  const slider = page.getByRole('slider', { name: '날짜로 이동' })
  await slider.focus()
  await page.keyboard.press('Home')
  await expect.poll(() => page.evaluate(() => scrollY)).toBe(0)
  await page.keyboard.press('ArrowDown')
  await expect(slider).toHaveAttribute('aria-valuenow', '1')
  await page.keyboard.press('End')
  await expect(page.locator(`[data-media-id="${seed.first}"]`)).toBeInViewport()
  expect(errors).toEqual([])
  await expectContractClean(request)
})

test('5,000장: 크게 보기는 날짜를 넘어 이어지고, 열 수가 바뀌어도 보던 사진이 남는다', async ({
  page,
  request,
}) => {
  const errors = watchErrors(page)
  await openSeeded(page, request)
  const second = page.getByTestId('photo-group').nth(1)
  const count = await second.getByTestId('photo-item').count()
  const before = await page.getByTestId('photo-group').first().getByTestId('photo-item').count()
  await second.getByTestId('photo-item').last().locator('button').click()
  const at = page.getByTestId('lightbox-count')
  await expect(at).toHaveText(new RegExp(`^${before + count} / 50\\d\\d$`))
  await page.keyboard.press('ArrowRight')
  await expect(at).toHaveText(new RegExp(`^${before + count + 1} / `))
  for (let i = 0; i < 30; i++) {
    await expect(page.getByRole('button', { name: '다음 사진' })).toBeEnabled()
    await page.keyboard.press('ArrowRight')
  }
  await expect(at).toHaveText(new RegExp(`^${before + count + 31} / `))
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('lightbox')).toHaveCount(0)

  // 접는 폰을 펼치거나 접는 것과 같다
  await page.evaluate(() => scrollTo(0, 20_000))
  // 격자는 다음 프레임에 새 범위를 그린다. 그 전에 읽으면 지나온 날짜가 기준이 된다
  await expect
    .poll(() =>
      page.evaluate(() =>
        [...document.querySelectorAll('[data-testid="photo-group"]')].some((e) => {
          const box = e.getBoundingClientRect()
          return box.bottom > 0 && box.top < innerHeight
        }),
      ),
    )
    .toBe(true)
  await settled(page)
  const top = () =>
    page.evaluate(() => {
      const all = [...document.querySelectorAll('[data-testid="photo-group"]')]
      return (all.filter((e) => e.getBoundingClientRect().top <= 1).at(-1) as HTMLElement).dataset
        .date
    })
  const date = await top()
  const size = page.viewportSize()!
  await page.setViewportSize({ width: size.width >= 640 ? 390 : 840, height: size.height })
  await settled(page)
  await expect.poll(top).toBe(date)
  await page.setViewportSize(size)
  await settled(page)
  await expect.poll(top).toBe(date)
  expect(errors).toEqual([])
})

test('문장 검색: 서버의 순서를 지키고, 동영상은 맞은 장면부터 재생한다', async ({
  page,
  request,
}, info) => {
  const errors = watchErrors(page)
  const id = await ongoingTripId(request)
  await login(page)
  await page.goto(`/trips/${id}/gallery`)
  await settled(page)
  await page.getByTestId('gallery-search').fill('크레페 거리 야경')
  const answer = page.waitForResponse((r) => new URL(r.url()).searchParams.has('q'))
  await page.getByTestId('gallery-search-run').click()
  const sent = ((await (await answer).json()).items as { id: string }[]).map((m) => m.id)
  expect(sent.length).toBeGreaterThan(1)
  await expect(tiles(page)).toHaveCount(sent.length)
  expect(
    await tiles(page).evaluateAll((l) => l.map((e) => (e as HTMLElement).dataset.mediaId)),
  ).toEqual(sent)

  await expect(page.getByTestId('match-time')).toHaveText('00:01')
  await shot(page, info, 'gallery-search-scene')
  // 시작 위치를 재생 중의 시각과 구분하려고 처음 옮긴 시각을 기록한다
  await page.evaluate(() =>
    document.addEventListener(
      'seeking',
      (e) => {
        const w = window as unknown as { __seeks: number[] }
        ;(w.__seeks ??= []).push((e.target as HTMLVideoElement).currentTime)
      },
      true,
    ),
  )
  await tiles(page)
    .filter({ has: page.getByTestId('match-time') })
    .locator('button')
    .click()
  const video = page.getByTestId('lightbox-video')
  await expect(video).toHaveAttribute('src', /seed-clip\.webm$/) // 재생본에는 번호가 없다
  await expect
    .poll(() =>
      video.evaluate((v: HTMLVideoElement) => !v.error && v.readyState >= 2 && v.currentTime >= 1),
    )
    .toBe(true)
  expect(
    await page.evaluate(() => (window as unknown as { __seeks: number[] }).__seeks[0]),
  ).toBeCloseTo(1, 1)
  await page.keyboard.press('Escape')
  await page.getByTestId('gallery-search-clear').click()
  await expect(page.getByTestId('day-grid')).toBeVisible()
  expect(errors).toEqual([])
  await expectContractClean(request)
})

test('변환 전 동영상: 재생 오류 대신 안내를 보인다', async ({ page, request }, info) => {
  const errors: string[] = []
  page.on('pageerror', (e) => errors.push(e.message))
  const id = await ongoingTripId(request)
  // 재생본이 아직 없는 MOV로 바꾼다
  const change = (m: Record<string, unknown>) => {
    if (m.media_type !== 'video') return
    m.mime_type = 'video/quicktime'
    m.variants = []
  }
  await page.route(/\/api\/v1\/media(\?|\/[0-9a-f-]{36}$)/, async (route) => {
    const response = await route.fetch()
    const body = await response.json()
    if (body.items) body.items.forEach(change)
    if (body.media) {
      change(body.media)
      body.variants = []
    }
    await route.fulfill({ response, json: body })
  })
  await login(page)
  await page.goto(`/trips/${id}/gallery?type=video`)
  await tiles(page).first().locator('button').click()
  await expect(page.getByTestId('video-notice')).toContainText(
    '휴대폰 앱이 변환하면 볼 수 있습니다',
  )
  await expect(page.getByTestId('lightbox-video')).toHaveCount(0)
  await shot(page, info, 'gallery-needs-convert')
  expect(errors).toEqual([])
})

test('여러 장 선택: 즐겨찾기, 휴지통, 되돌리기가 저장된다', async ({ page, request }, info) => {
  const errors = watchErrors(page)
  const id = await ongoingTripId(request)
  await login(page)
  await page.goto(`/trips/${id}/gallery`)
  await settled(page)
  const all = await tiles(page).count()
  const ids = await tiles(page).evaluateAll((l) =>
    l.map((e) => (e as HTMLElement).dataset.mediaId!),
  )
  const tile = (i: number) => page.locator(`[data-media-id="${ids[i]}"] button`)

  // 길게 누르면 선택이 시작되고 사진은 열리지 않는다
  const box = (await tile(0).boundingBox())!
  await page.mouse.move(box.x + 20, box.y + 20)
  await page.mouse.down()
  await expect(page.getByTestId('selection-count')).toHaveText('1장')
  await page.mouse.up()
  await expect(page.getByTestId('lightbox')).toHaveCount(0)
  await expect(tile(0)).toHaveAttribute('aria-pressed', 'true')
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('selection-bar')).toHaveCount(0)

  const favorites = async () =>
    (await mockApi(request, 'GET', `/media?tripId=${id}&favorite=true&limit=100`)).items.map(
      (m: { id: string }) => m.id,
    ) as string[]
  const had = await favorites()
  const plain = ids.flatMap((x, i) => (had.includes(x) ? [] : [i])).slice(0, 2)
  await page.getByTestId('gallery-select').click()
  for (const i of plain) await tile(i).click()
  await shot(page, info, 'gallery-selecting')
  await noOverflow(page, '선택 막대')
  await page.getByTestId('selection-favorite').click()
  await expect(page.getByTestId('toast').last()).toContainText('2장을 즐겨찾기에 추가했습니다.')
  await expect(page.getByTestId('selection-bar')).toHaveCount(0)
  expect((await favorites()).sort()).toEqual([...had, ...plain.map((i) => ids[i]!)].sort())

  // 즐겨찾기로 버전이 바뀐 사진도 충돌 없이 옮겨진다
  await page.getByTestId('gallery-select').click()
  for (const i of plain) await tile(i).click()
  await page.getByTestId('selection-trash').click()
  await expect(page.getByTestId('toast').last()).toContainText('2장을 휴지통으로 옮겼습니다.')
  await expect(tiles(page)).toHaveCount(all - 2)
  const trashed = await mockApi(request, 'GET', '/media?deleted=true&limit=100')
  expect(trashed.items).toHaveLength(2)
  await page.getByTestId('toast-action').last().click()
  await expect(page.getByTestId('toast').last()).toContainText('2장을 복원했습니다.')
  await expect(tiles(page)).toHaveCount(all)
  await page.reload()
  await settled(page)
  await expect(tiles(page)).toHaveCount(all)
  expect((await mockApi(request, 'GET', '/media?deleted=true&limit=100')).items).toEqual([])
  expect(errors).toEqual([])
  await expectContractClean(request)
})

test('사진 한 장: 정보, 확대, 키보드, 휴지통과 복원', async ({ page, request }, info) => {
  const errors = watchErrors(page)
  const seed = await seedMedia(request, { count: 40, days: 2 })
  await login(page)
  await page.goto('/gallery')
  await settled(page)
  const photo = tiles(page)
    .filter({ hasNot: page.getByTestId('video-badge') })
    .first()
  await photo.locator('button').click()
  const stage = page.getByTestId('zoom-stage')
  await page.getByTestId('zoom-in').click()
  await expect(stage).toHaveAttribute('data-scale', '1.60')
  await page.keyboard.press('0')
  await expect(stage).toHaveAttribute('data-scale', '1.00')
  await page.getByTestId('lightbox-image').dblclick()
  await expect(stage).toHaveAttribute('data-scale', '2.50')
  const pressed = await page.getByTestId('lightbox-favorite').getAttribute('aria-pressed')
  await page.keyboard.press('f')
  await expect(page.getByTestId('lightbox-favorite')).toHaveAttribute(
    'aria-pressed',
    pressed === 'true' ? 'false' : 'true',
  )
  await page.getByTestId('lightbox-info').click()
  await expect(page.getByTestId('media-info')).toContainText('보관됨')
  await shot(page, info, 'lightbox-info')
  // 시트 위에 시트를 열고 하나씩 닫는다
  await page.getByTestId('media-album').click()
  await expect(page.getByRole('dialog', { name: '앨범에 추가' })).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.getByRole('dialog', { name: '앨범에 추가' })).toHaveCount(0)
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('media-info')).toHaveCount(0)
  await expect(page.getByTestId('lightbox')).toBeVisible()
  // 시트가 쌓은 방문 기록을 되돌리는 중에 주소를 옮기면 그 이동이 취소된다. 크게 보기의 기록만 남을 때까지 기다린다
  await page.waitForFunction(() => window.history.state?.journeyLayer === 1)

  await page.goto(`/media/${seed.last}`)
  await expect(page.getByTestId('media-info')).toContainText('2024년 1월 2일')
  await noOverflow(page, '사진 한 장')
  await shot(page, info, 'media-page')
  await expect(page.getByTestId('media-next')).toBeVisible()
  await page.keyboard.press('ArrowRight')
  await expect(page).not.toHaveURL(new RegExp(seed.last))
  await expect(page.getByTestId('media-prev')).toBeVisible()
  await page.keyboard.press('ArrowLeft')
  await expect(page).toHaveURL(new RegExp(seed.last))
  await page.getByTestId('media-trash').click()
  await expect(page.getByTestId('media-restore')).toBeVisible()
  await page.getByTestId('media-restore').click()
  await expect(page.getByTestId('media-trash')).toBeVisible()
  expect(errors).toEqual([])
  await expectContractClean(request)
})

test('보기 전환: 지도, 앨범, 정리할 사진, 공유', async ({ page, request }) => {
  const errors = watchErrors(page)
  const id = await ongoingTripId(request)
  await login(page)
  await page.goto(`/trips/${id}/gallery`)
  await settled(page)
  await page.getByTestId('axis-place').click()
  await expect(page.getByTestId('map')).toBeVisible()
  await page.getByTestId('axis-day').click()
  await page.getByTestId('gallery-share').click()
  await expect(page.getByRole('dialog')).toBeVisible()
  await page.keyboard.press('Escape')
  await page.getByTestId('gallery-sparkles').click()
  await expect(page).toHaveURL(new RegExp(`/trips/${id}/gallery/cleanup$`))
  await page.goBack()
  await page.getByTestId('gallery-images').click()
  await expect(page).toHaveURL(/\/albums$/)
  await page.goto('/gallery')
  await settled(page)
  await expect(page.getByTestId('gallery-share')).toHaveCount(0)
  await expect(page.getByTestId('gallery-sparkles')).toHaveAttribute('href', '/gallery/cleanup')
  expect(errors).toEqual([])
  expect((await mockStats(request)).api.validationFailures).toEqual([])
})

test('지도: 사진을 누르면 크게 보기를 열고, 닫으면 보던 지도가 남는다', async ({
  page,
  request,
}, info) => {
  const errors = watchErrors(page)
  const zooms: string[] = []
  page.on('request', (r) => {
    const url = new URL(r.url())
    if (url.pathname === '/api/v1/media/map') zooms.push(url.searchParams.get('zoom')!)
  })
  const id = await ongoingTripId(request)
  // 여행의 기본 사진에는 위치가 없다
  await seedMedia(request, { count: 40, days: 4, tripId: id })
  const items: { id: string; media_type: string; geom?: { lat: number; lng: number } }[] = (
    await mockApi(request, 'GET', `/media?tripId=${id}&mediaType=photo&limit=100`)
  ).items
  const near = (m: (typeof items)[number], x: (typeof items)[number]) =>
    !!m.geom &&
    !!x.geom &&
    Math.abs(m.geom.lat - x.geom.lat) < 0.002 &&
    Math.abs(m.geom.lng - x.geom.lng) < 0.002
  // 둘레에 다른 사진이 없어 묶이지 않는 사진
  const alone = items.find((m) => m.geom && items.filter((x) => near(m, x)).length === 1)!
  await login(page)
  await page.goto(`/trips/${id}/gallery?axis=place`)
  const map = page.getByTestId('media-map').getByTestId('map')
  await expect(map).not.toHaveAttribute('data-marker-count', '0')
  const { lat, lng } = alone.geom!
  await map.evaluate(
    (el, detail) => el.dispatchEvent(new CustomEvent('mock-map:view', { detail })),
    {
      west: lng - 0.001,
      south: lat - 0.001,
      east: lng + 0.001,
      north: lat + 0.001,
      zoom: 18,
    },
  )
  await expect(map).toHaveAttribute('data-marker-count', '1')
  const before = zooms.length
  await map.getByRole('button', { name: '사진 열기' }).click()
  const image = page.getByTestId('lightbox-image')
  await expect(image).toBeVisible()
  await expect
    .poll(() => image.evaluate((e: HTMLImageElement) => e.complete && e.naturalWidth > 0))
    .toBe(true)
  await shot(page, info, 'gallery-map-lightbox')
  // 연 사진이 누른 사진인지 즐겨찾기를 바꿔 확인한다
  const favorite = async () =>
    (await mockApi(request, 'GET', `/media/${alone.id}`)).media.is_favorite as boolean
  const had = await favorite()
  await page.getByTestId('lightbox-favorite').click()
  await expect.poll(favorite).toBe(!had)
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('lightbox')).toHaveCount(0)
  await expect(map).toHaveAttribute('data-marker-count', '1')
  expect(zooms.slice(before).filter((z) => z !== '18')).toEqual([])
  expect(errors).toEqual([])
  await expectContractClean(request)
})

test('여행 전체의 원본 내려받기를 갤러리에서 연다', async ({ page, request }, info) => {
  const errors = watchErrors(page)
  const id = await ongoingTripId(request)
  await login(page)
  await page.goto('/gallery')
  await settled(page)
  // 모든 여행의 사진에는 두지 않는다
  await expect(page.getByTestId('gallery-download')).toHaveCount(0)
  await page.goto(`/trips/${id}/gallery`)
  await settled(page)
  await noOverflow(page, '내려받기 버튼')
  await page.getByTestId('gallery-download').click()
  await expect(page.getByRole('dialog', { name: '원본 내려받기' })).toBeVisible()
  await expect(page.getByTestId('download-ready')).toBeVisible()
  const made = page.waitForResponse(
    (r) => new URL(r.url()).pathname === '/api/v1/downloads' && r.request().method() === 'POST',
  )
  await page.getByTestId('download-server').click()
  const result = (await (await made).json()) as { items: { item_count: number }[] }
  // 예약 바우처를 빼고 원본이 있는 사진과 동영상을 모두 담는다
  const all: { media_type: string; original_state?: string }[] = (
    await mockApi(request, 'GET', `/media?tripId=${id}&limit=100`)
  ).items
  const stored = all.filter(
    (m) => m.media_type !== 'voucher' && (m.original_state ?? 'stored') === 'stored',
  )
  expect(stored.length).toBeGreaterThan(0)
  expect(result.items.reduce((n, x) => n + x.item_count, 0)).toBe(stored.length)
  await expect(page.getByTestId('download-link')).toHaveCount(result.items.length)
  await shot(page, info, 'gallery-download-trip')
  await page.keyboard.press('Escape')
  await expect(page.getByRole('dialog')).toHaveCount(0)
  expect(errors).toEqual([])
  await expectContractClean(request)
})

for (const theme of ['light', 'dark'] as const)
  test(`화면 모드 ${theme}: 320px와 일본어`, async ({ page, request }, info) => {
    const errors = watchErrors(page)
    await page.addInitScript((t) => localStorage.setItem('journey:theme', t), theme)
    await seedMedia(request, { count: 300, days: 20 })
    await login(page)
    const size = page.viewportSize()!
    const check = async (name: string) => {
      await expect(page.locator('html')).toHaveAttribute('data-theme', theme)
      await noOverflow(page, name)
      await shot(page, info, `${theme}-${name}`)
      await page.setViewportSize({ width: 320, height: size.height })
      await noOverflow(page, `${name} 320px`)
      await shot(page, info, `${theme}-${name}-320`)
      await page.setViewportSize(size)
    }
    await page.goto('/gallery')
    await settled(page)
    await check('gallery')
    await page.getByTestId('gallery-select').click()
    await tiles(page).first().locator('button').click()
    await check('gallery-selection')
    await page.getByTestId('selection-clear').click()
    await tiles(page).first().locator('button').click()
    await check('lightbox')
    await page.getByTestId('lightbox-info').click()
    await expect(page.getByTestId('media-info')).toBeVisible()
    await check('lightbox-info')

    // 사진 설명과 여행 이름은 자료이므로 화면의 문구만 본다
    await page.evaluate(() => localStorage.setItem('journey:lang', 'ja'))
    const id = (await mockApi(request, 'GET', '/media?limit=1')).items[0].id
    for (const path of ['/gallery', `/media/${id}`]) {
      await page.goto(path)
      await expect(page.locator('html')).toHaveAttribute('lang', 'ja')
      await expect(
        path === '/gallery' ? tiles(page).first() : page.getByTestId('media-info'),
      ).toBeVisible()
      await noOverflow(page, `일본어 ${path}`)
      await shot(page, info, `${theme}-ja-${path === '/gallery' ? 'gallery' : 'media'}`)
    }
    expect(errors).toEqual([])
  })
