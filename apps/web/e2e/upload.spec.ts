import { createHash, randomFillSync } from 'node:crypto'
import { utimesSync, writeFileSync } from 'node:fs'
import {
  expect,
  test,
  type APIRequestContext,
  type Locator,
  type Page,
  type TestInfo,
} from '@playwright/test'
import {
  expectContractClean,
  expectNoPartResent,
  login,
  mockApi,
  mockStats,
  mockUploads,
  ongoingTripId,
  resetMock,
  shot,
} from './helpers'

const MIB = 1024 ** 2
const MTIME = new Date('2026-12-03T01:02:03Z')
const DONE = { timeout: 30_000 }

/** 새로고침한 뒤에도 같은 파일로 고를 수 있게 디스크에 두고 수정 시각을 고정한다 */
function bigFile(info: TestInfo, name: string, size = 20 * MIB) {
  const bytes = randomFillSync(Buffer.alloc(size))
  const path = info.outputPath(name)
  writeFileSync(path, bytes)
  utimesSync(path, MTIME, MTIME)
  return { path, sha256: createHash('sha256').update(bytes).digest('hex') }
}

async function openGallery(page: Page, request: APIRequestContext): Promise<void> {
  await page.goto(`/trips/${await ongoingTripId(request)}/gallery`)
  await expect(page.getByTestId('photo-item').first()).toBeVisible()
}

const pick = (page: Page, ...paths: string[]) =>
  page.getByTestId('upload-input').setInputFiles(paths)
const row = (page: Page, name: string): Locator =>
  page.getByTestId('upload-item').filter({ hasText: name })
/** 저장소에 올라간 조각의 번호 */
const received = async (request: APIRequestContext) =>
  (await mockStats(request)).parts
    .filter((p) => p.received > 0)
    .map((p) => p.number)
    .sort()

/** `/uploads`로 보낸 요청. 경로에서 번호를 뺀 이름으로 남긴다 */
function watchRequests(page: Page) {
  const ops: string[] = []
  page.on('request', (r) => {
    const m = /\/api\/v1\/uploads(?:\/[^/]+)?(\/[\w:]+)?$/.exec(r.url())
    if (m && r.method() !== 'OPTIONS') ops.push(`${r.method()} ${m[1] ?? ''}`.trim())
  })
  return { count: (op: string) => ops.filter((x) => x === op).length }
}

/** 조각 1, 2만 저장소에 올라간 상태로 새로고침한다 */
async function interrupt(page: Page, request: APIRequestContext, path: string): Promise<void> {
  await mockUploads(request, { failPart: { number: 3, status: 503, times: 99 } })
  await pick(page, path)
  await expect.poll(() => received(request), DONE).toEqual([1, 2])
  await page.reload()
  await expect(page.getByTestId('photo-item').first()).toBeVisible()
  await mockUploads(request, { failPart: null })
}

test.beforeEach(async ({ page, request }) => {
  await resetMock(request)
  await login(page, 'x509')
  await openGallery(page, request)
})

test('새로고침한 뒤 같은 파일을 고르면 남은 조각만 보내고, 합친 파일의 SHA-256이 같다', async ({
  page,
  request,
}, info) => {
  const file = bigFile(info, 'long.mp4')
  const requests = watchRequests(page)
  await interrupt(page, request, file.path)
  await pick(page, file.path)
  await expect(row(page, 'long.mp4')).toHaveAttribute('data-state', 'done', DONE)

  const parts = await expectNoPartResent(request)
  expect(parts.map((p) => p.number).sort()).toEqual([1, 2, 3])
  expect(parts.every((p) => p.received === 1)).toBe(true)
  expect(new Set(parts.map((p) => p.uploadId)).size).toBe(1)
  const { uploads } = await mockStats(request)
  expect(uploads).toMatchObject([{ kind: 'media', sha256Matches: true, size: 20 * MIB }])
  expect(requests.count('POST')).toBe(1)
  const detail = await mockApi(request, 'GET', `/media/${uploads[0]!.mediaId}`)
  expect(detail).toMatchObject({ original_name: 'long.mp4', media: { sha256_hex: file.sha256 } })
  await expectContractClean(request)
})

test('이름, 크기, 수정 시각이 같아도 내용이 다르면 새로 올린다', async ({
  page,
  request,
}, info) => {
  await interrupt(page, request, bigFile(info, 'same.mp4').path)
  await pick(page, bigFile(info, 'same.mp4').path)
  await expect(row(page, 'same.mp4')).toHaveAttribute('data-state', 'done', DONE)

  const { parts, uploads } = await mockStats(request)
  const [before, after] = [...new Set(parts.map((p) => p.uploadId))]
  expect(after).toBeTruthy()
  const numbers = (id: string) =>
    parts
      .filter((p) => p.uploadId === id && p.received === 1)
      .map((p) => p.number)
      .sort()
  expect(numbers(before!)).toEqual([1, 2])
  expect(numbers(after!)).toEqual([1, 2, 3])
  expect(uploads).toMatchObject([{ uploadId: after, sha256Matches: true }])
  await expectContractClean(request)
})

test('주소의 기한이 지나 403이 나오면 남은 조각만 다시 서명받아 끝낸다', async ({
  page,
  request,
}, info) => {
  const requests = watchRequests(page)
  await mockUploads(request, { expireAtPart: 3 })
  await pick(page, bigFile(info, 'expire.mp4', 44 * MIB).path)
  await expect(row(page, 'expire.mp4')).toHaveAttribute('data-state', 'done', DONE)
  const parts = await expectNoPartResent(request)
  expect(parts).toHaveLength(6)
  expect(parts.find((p) => p.number === 3)!.rejected).toBe(1)
  expect(requests.count('POST /parts:sign')).toBeGreaterThan(1)
  await expectContractClean(request)
})

test('멈추면 전송을 중단하고, 이어서 올리면 남은 조각을 보낸다', async ({
  page,
  request,
}, info) => {
  // 마지막 조각을 계속 실패시켜 화면을 확인하는 동안 끝나지 않게 한다
  await mockUploads(request, { delayMs: 300, failPart: { number: 6, status: 503, times: 99 } })
  const name = `${'long-file-name-'.repeat(6)}.mp4`
  await pick(page, bigFile(info, name, 44 * MIB).path)
  const item = row(page, name)
  await expect.poll(async () => (await received(request)).length, DONE).toBeGreaterThanOrEqual(3)
  await expect(item.getByRole('progressbar')).toHaveAttribute('aria-valuetext', /\d+%/)
  // 긴 이름과 진행률이 있어도 가로로 넘치지 않는다
  const tray = page.getByTestId('upload-tray')
  expect(await tray.evaluate((e) => e.scrollWidth - e.clientWidth)).toBe(0)
  await shot(page, info, 'upload-progress')
  await item.getByTestId('upload-pause').click()
  await expect(item).toHaveAttribute('data-state', 'paused')

  // 이미 저장소에 도착한 조각이 기록된 뒤에는 어떤 조각도 보내지 않는다
  await page.waitForTimeout(1000)
  const stopped = (await mockStats(request)).parts
  await shot(page, info, 'upload-paused')
  await page.waitForTimeout(5000)
  expect((await mockStats(request)).parts).toEqual(stopped)

  await mockUploads(request, { failPart: null })
  await item.getByTestId('upload-resume').click()
  await expect(item).toHaveAttribute('data-state', 'done', DONE)
  expect(await expectNoPartResent(request)).toHaveLength(6)
  await expectContractClean(request)
})

test('취소하면 DELETE를 한 번 보내고, 같은 파일을 다시 고르면 처음부터 올린다', async ({
  page,
  request,
}, info) => {
  const requests = watchRequests(page)
  const { path } = bigFile(info, 'cancel.mp4')
  await mockUploads(request, { failPart: { number: 3, status: 503, times: 99 } })
  await pick(page, path)
  await expect.poll(() => received(request), DONE).toEqual([1, 2])
  await row(page, 'cancel.mp4').getByTestId('upload-cancel').click()
  await expect(page.getByTestId('upload-tray')).toHaveCount(0)
  await expect.poll(async () => (await mockStats(request)).aborted.length).toBe(1)
  expect(requests.count('DELETE')).toBe(1)
  expect((await mockStats(request)).uploads).toEqual([])

  await mockUploads(request, { failPart: null })
  await pick(page, path)
  await expect(row(page, 'cancel.mp4')).toHaveAttribute('data-state', 'done', DONE)
  const { parts, aborted } = await mockStats(request)
  expect(parts.filter((p) => p.uploadId !== aborted[0] && p.received === 1)).toHaveLength(3)
  expect(requests.count('DELETE')).toBe(1)
  await expectContractClean(request)
})

test('같은 여행에 있는 파일은 보내지 않고 「이미 있음」으로 끝낸다', async ({
  page,
  request,
}, info) => {
  const { path } = bigFile(info, 'twice.mp4', 9 * MIB)
  await pick(page, path)
  await expect(row(page, 'twice.mp4')).toHaveAttribute('data-state', 'done', DONE)
  await expect(page.getByTestId('upload-tray')).toHaveCount(0)
  await pick(page, path)
  await expect(row(page, 'twice.mp4')).toContainText('이미 있음')
  await expectNoPartResent(request)
  expect((await mockStats(request)).uploads).toHaveLength(1)
  await expectContractClean(request)
})

test('연결이 끊긴 조각은 다시 보내고, 받지 않는 형식은 요청하지 않는다', async ({
  page,
  request,
}, info) => {
  const requests = watchRequests(page)
  await mockUploads(request, { failPart: { number: 2, status: 0, times: 1 } })
  await pick(page, bigFile(info, 'drop.mp4').path, bigFile(info, 'note.pdf', 10).path)
  await expect(row(page, 'drop.mp4')).toHaveAttribute('data-state', 'done', DONE)
  const parts = await expectNoPartResent(request)
  expect(parts.find((p) => p.number === 2)!.rejected).toBe(1)
  expect(requests.count('POST')).toBe(1)

  await expect(row(page, 'note.pdf')).toContainText('올릴 수 없는 형식입니다')
  await shot(page, info, 'upload-rejected')
  await page.getByTestId('upload-dismiss').click()
  await expect(page.getByTestId('upload-tray')).toHaveCount(0)
  await expectContractClean(request)
})
