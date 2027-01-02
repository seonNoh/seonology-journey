import { randomBytes } from 'node:crypto'
import { readFile, writeFile } from 'node:fs/promises'
import { resolve } from 'node:path'
import { expect, test, type APIRequestContext, type Page } from '@playwright/test'
import { build, type Rolldown } from 'vite'
import type { DownloadSource } from '../src/features/media/download/types'
import {
  expectContractClean,
  login,
  MOCK,
  mockApi,
  mockDownloads,
  mockStats,
  ongoingTripId,
  readZip,
  resetMock,
  sha256Hex,
  shot,
} from './helpers'
import { uuidv7 } from './mock-server/util'

/**
 * 원본 내려받기 시트. 시트를 여는 화면과 관계없이 시험하도록, 시트만 여는 작은 화면을 본 앱과 같은 설정으로
 * 빌드해 시험용 빌드 폴더 아래에 둔다. 로그인, API, 원본 파일은 목 서버의 실제 경로를 쓴다.
 */
const BASE = '/__download/'
const ROOT = resolve(import.meta.dirname, '..')
const OUT = resolve(ROOT, process.env.E2E_DIST ?? 'dist-e2e', `.${BASE}`)
const ENTRY = 'virtual:download-sheet'
const HARNESS = `
import '/src/index.css'
import { createElement, useState } from 'react'
import { createRoot } from 'react-dom/client'
import i18n, { i18nComplete } from '/src/app/i18n'
import { initAuth } from '/src/api/auth'
import { DownloadSheet } from '/src/features/media/download/DownloadSheet'

const { source, lang, theme } = JSON.parse(sessionStorage.getItem('download-sheet'))
function Harness() {
  const [open, setOpen] = useState(true)
  return createElement('main', null,
    createElement('button', { onClick: () => setOpen(true) }, 'open-sheet'),
    createElement(DownloadSheet, { open, onClose: () => setOpen(false), source }))
}
if (theme) document.documentElement.dataset.theme = theme
const auth = await initAuth()
await i18nComplete
if (lang) { await i18n.reloadResources([lang]); await i18n.changeLanguage(lang) }
if (!auth.authenticated) throw new Error('로그인하지 않았습니다')
createRoot(document.getElementById('root')).render(createElement(Harness))
`

test.beforeAll(async () => {
  Object.assign(process.env, {
    VITE_API_BASE: MOCK,
    VITE_KEYCLOAK_URL: MOCK,
    VITE_MAP_PROVIDER: 'mock',
  })
  const result = (await build({
    root: ROOT,
    base: BASE,
    logLevel: 'error',
    plugins: [
      {
        name: 'download-sheet',
        resolveId: (id) => (id === ENTRY ? `\0${ENTRY}.js` : undefined),
        load: (id) => (id === `\0${ENTRY}.js` ? HARNESS : undefined),
      },
    ],
    build: {
      outDir: OUT,
      emptyOutDir: true,
      minify: false,
      target: 'esnext',
      rolldownOptions: { input: ENTRY },
    },
  })) as Rolldown.RolldownOutput
  const head = result.output.map((o) => {
    if (o.fileName.endsWith('.css')) return `<link rel="stylesheet" href="${BASE}${o.fileName}">`
    return o.type === 'chunk' && o.isEntry
      ? `<script type="module" src="${BASE}${o.fileName}"></script>`
      : ''
  })
  await writeFile(
    resolve(OUT, 'index.html'),
    `<!doctype html><html lang="ko"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">${head.join('')}<body><div id="root"></div></body></html>`,
  )
})

let consoleErrors: string[] = []

test.beforeEach(async ({ page, request }) => {
  await resetMock(request)
  consoleErrors = []
  page.on('console', (m) => m.type() === 'error' && consoleErrors.push(m.text()))
  page.on('pageerror', (e) => consoleErrors.push(e.message))
})

/** 저장 창 대신 브라우저의 전용 저장소(OPFS)에 쓴다. 쓰기, 닫기, 취소, 지우기는 Chromium의 실제 동작이다 */
async function mockPicker(page: Page): Promise<void> {
  await page.addInitScript(() => {
    const calls: unknown[] = []
    Object.assign(window, {
      pickerCalls: calls,
      showSaveFilePicker: async (options: { suggestedName: string }) => {
        calls.push({ name: options.suggestedName, active: navigator.userActivation.isActive })
        const root = await navigator.storage.getDirectory()
        return root.getFileHandle('saved.zip', { create: true })
      },
    })
  })
}

const removePicker = (page: Page) =>
  page.addInitScript(() => Object.assign(window, { showSaveFilePicker: undefined }))

/** 저장한 zip. 파일이 없으면 null이다 */
async function savedFile(page: Page): Promise<Buffer | null> {
  const text = await page.evaluate(async () => {
    const root = await navigator.storage.getDirectory()
    const handle = await root.getFileHandle('saved.zip').catch(() => null)
    if (!handle) return null
    const bytes = new Uint8Array(await (await handle.getFile()).arrayBuffer())
    let out = ''
    for (let i = 0; i < bytes.length; i += 32_768)
      out += String.fromCharCode(...bytes.subarray(i, i + 32_768))
    return btoa(out)
  })
  return text === null ? null : Buffer.from(text, 'base64')
}

async function openSheet(
  page: Page,
  source: DownloadSource,
  look: { lang?: string; theme?: string } = {},
): Promise<void> {
  await login(page)
  await page.evaluate(
    (v) => sessionStorage.setItem('download-sheet', v),
    JSON.stringify({ source, ...look }),
  )
  await page.goto(BASE)
  await expect(page.getByTestId('download-ready')).toBeVisible()
}

interface Item {
  id: string
  media_type: string
  sha256_hex: string
  original_name: string
  original_state: string
}

const SAME_NAME = '같은 이름.png'

async function upload(
  request: APIRequestContext,
  trip_id: string,
  over: { role?: string; media_id?: string; original_skipped?: boolean; mime_type: string },
): Promise<string> {
  const bytes = randomBytes(5000)
  const media_id = over.media_id ?? uuidv7()
  const made = await mockApi(request, 'POST', '/uploads', {
    id: uuidv7(),
    media_id,
    role: 'original',
    trip_id,
    byte_size: bytes.length,
    sha256_hex: sha256Hex(bytes),
    original_name: over.mime_type === 'image/png' ? SAME_NAME : 'MOV_0001.mov',
    taken_at: '2026-12-31T15:04:05Z',
    taken_tz: 'Asia/Tokyo',
    ...over,
  })
  if (made.target) {
    const put = await request.put(made.target.url, { data: bytes, headers: made.target.headers })
    expect(put.ok()).toBeTruthy()
    await mockApi(request, 'POST', `/uploads/${made.id}/complete`, {})
  }
  return media_id
}

/** 진행 중인 여행에 이름과 촬영 시각이 같은 사진 2장과 원본을 올리지 않은 동영상을 더한다 */
async function prepare(request: APIRequestContext) {
  const tripId = await ongoingTripId(request)
  await upload(request, tripId, { mime_type: 'image/png' })
  await upload(request, tripId, { mime_type: 'image/png' })
  const video = { mime_type: 'video/quicktime', original_skipped: true }
  const media_id = await upload(request, tripId, video)
  await upload(request, tripId, { mime_type: 'video/webm', role: 'playback', media_id })
  const all: Item[] = []
  for (let cursor = ''; ; ) {
    const page = await mockApi(request, 'GET', `/media?tripId=${tripId}&limit=100${cursor}`)
    all.push(...page.items)
    if (!page.nextCursor) break
    cursor = `&cursor=${encodeURIComponent(page.nextCursor)}`
  }
  const stored = all.filter((m) => m.media_type !== 'voucher' && m.original_state === 'stored')
  expect(stored.length).toBeGreaterThan(3)
  expect(all.find((m) => m.id === media_id)?.original_state).toBe('skipped')
  return { tripId, stored, skippedId: media_id }
}

/** 이름의 형식과 내용의 SHA-256이 서버의 기록과 같은지 확인한다 */
function expectOriginals(zip: Buffer, expected: Item[]): string[] {
  const entries = readZip(zip)
  const names = entries.map((e) => e.name)
  for (const name of names) expect(name).toMatch(/^\d{8}_\d{6}_/)
  expect(new Set(names).size).toBe(names.length)
  expect(entries.map((e) => e.sha256).sort()).toEqual(expected.map((m) => m.sha256_hex).sort())
  for (const e of entries) {
    const original = expected.find((m) => m.sha256_hex === e.sha256)!.original_name
    if (original !== SAME_NAME) expect(e.name.slice(16)).toBe(original)
  }
  return names
}

test('저장 창: 브라우저가 만든 zip의 이름과 내용이 원본과 같다', async ({
  page,
  request,
}, info) => {
  const { tripId, stored } = await prepare(request)
  await mockPicker(page)
  await openSheet(page, { kind: 'trip', tripId, title: '도쿄/겨울' })
  await shot(page, info, 'download-ready')
  await page.getByTestId('download-save').click()
  await expect(page.getByTestId('download-saved')).toContainText(`원본 ${stored.length}개`)
  await expect(page.getByTestId('download-skipped')).toContainText('1개는 제외')
  await shot(page, info, 'download-saved')

  const names = expectOriginals((await savedFile(page))!, stored)
  expect(names.filter((n) => n.startsWith('20270101_000405_같은 이름')).sort()).toEqual([
    '20270101_000405_같은 이름.png',
    '20270101_000405_같은 이름_2.png',
  ])
  expect(
    await page.evaluate(() => (window as unknown as { pickerCalls: unknown }).pickerCalls),
  ).toEqual([{ name: '도쿄겨울.zip', active: true }])
  // 서버 zip은 만들지 않았다
  expect((await mockStats(request)).downloads).toEqual([])
  expect(consoleErrors).toEqual([])
  await expectContractClean(request)
})

test('저장 창: 앨범의 사진만 담는다', async ({ page, request }) => {
  const { stored } = await prepare(request)
  const chosen = stored.slice(0, 3)
  const album = await mockApi(request, 'POST', '/albums', {
    id: uuidv7(),
    title: '고른 사진',
    media_ids: chosen.map((m) => m.id),
  })
  await mockPicker(page)
  await openSheet(page, { kind: 'album', albumId: album.id, title: '고른 사진' })
  await page.getByTestId('download-save').click()
  await expect(page.getByTestId('download-saved')).toBeVisible()
  expectOriginals((await savedFile(page))!, chosen)
  await expectContractClean(request)
})

test('저장 창: 중단하거나 실패하면 미완성 파일이 남지 않는다', async ({ page, request }, info) => {
  const { tripId, stored } = await prepare(request)
  await mockPicker(page)
  await openSheet(page, { kind: 'trip', tripId, title: '도쿄' })

  // 두 번째 원본부터 응답을 늦춰 받는 중에 중단한다
  let asked = 0
  await page.route(`${MOCK}/files/**`, async (route) => {
    if (++asked > 1) await new Promise((r) => setTimeout(r, 3000))
    await route.continue().catch(() => {})
  })
  await page.getByTestId('download-save').click()
  await expect(page.getByTestId('download-saving')).toContainText(`1 / ${stored.length}개`)
  await shot(page, info, 'download-saving')
  await page.getByTestId('download-stop').click()
  await expect(page.getByText('저장을 중단했습니다.')).toBeVisible()
  await expect.poll(() => savedFile(page)).toBeNull()

  await page.unroute(`${MOCK}/files/**`)
  await page.route(`${MOCK}/files/**`, (route) => route.fulfill({ status: 403 }))
  await page.getByTestId('download-save').click()
  await expect(page.getByRole('alert')).toBeVisible()
  await expect.poll(() => savedFile(page)).toBeNull()

  // 같은 시트에서 다시 시도하면 저장한다
  await page.unroute(`${MOCK}/files/**`)
  await page.getByTestId('download-save').click()
  await expect(page.getByTestId('download-saved')).toBeVisible()
  expectOriginals((await savedFile(page))!, stored)
})

test('저장 창이 없는 브라우저: 서버 zip을 나눠 받는다', async ({ page, request }, info) => {
  const { stored, skippedId } = await prepare(request)
  await mockDownloads(request, { maxBytes: 50_000 })
  await removePicker(page)
  await openSheet(page, {
    kind: 'media',
    mediaIds: [...stored.map((m) => m.id), skippedId],
    title: '도쿄',
  })
  await expect(page.getByTestId('download-save')).toHaveCount(0)
  const made = page.waitForResponse((r) => r.url() === `${MOCK}/api/v1/downloads`)
  await page.getByTestId('download-server').click()
  expect((await made).status()).toBe(201)
  await expect(page.getByTestId('download-skipped')).toContainText('1개는 제외')
  await shot(page, info, 'download-links')

  const links = page.getByTestId('download-link')
  const count = await links.count()
  expect(count).toBeGreaterThan(1)
  const found: string[] = []
  for (let i = 0; i < count; i++) {
    expect(await links.nth(i).getAttribute('href')).toContain(`${MOCK}/api/v1/public/downloads/`)
    const waiting = page.waitForEvent('download')
    await links.nth(i).click()
    const zip = await readFile(await (await waiting).path())
    const shas = new Set(readZip(zip).map((e) => e.sha256))
    expectOriginals(
      zip,
      stored.filter((m) => shas.has(m.sha256_hex)),
    )
    found.push(...shas)
  }
  expect(found.sort()).toEqual(stored.map((m) => m.sha256_hex).sort())
  // 받은 뒤에도 시트가 그대로 있다
  await expect(links).toHaveCount(count)
  const stats = await mockStats(request)
  expect(stats.downloads.map((d) => d.completed)).toEqual(Array(count).fill(true))
  expect(stats.api.publicWithAuth).toBe(0)
  expect(consoleErrors).toEqual([])
  await expectContractClean(request)
})

test('한 장: 원본 파일을 바로 받는다', async ({ page, request }) => {
  const { stored } = await prepare(request)
  const item = stored.find((m) => m.original_name === SAME_NAME)!
  await openSheet(page, { kind: 'media', mediaIds: [item.id] })
  const waiting = page.waitForEvent('download')
  await page.getByTestId('download-file').click()
  const file = await waiting
  expect(file.suggestedFilename()).toBe(`20270101_000405_${SAME_NAME}`)
  expect(sha256Hex(await readFile(await file.path()))).toBe(item.sha256_hex)
  await expect(page.getByTestId('download-ready')).toBeVisible()
})

test('일본어, 어두운 화면, 폭 320px에서 넘치지 않는다', async ({ page, request }, info) => {
  const { tripId } = await prepare(request)
  await page.setViewportSize({ width: 320, height: 720 })
  await mockPicker(page)
  await openSheet(page, { kind: 'trip', tripId, title: '東京' }, { lang: 'ja', theme: 'dark' })
  const dialog = page.getByRole('dialog')
  const check = async () => {
    // 파일 이름은 사용자가 적은 여행의 제목이다
    const text = (await dialog.innerText()).replace(/^.*\.zip$/gm, '')
    expect(text).not.toMatch(/[\u1100-\u11ff\u3130-\u318f\uac00-\ud7af]/)
    const over = await dialog.evaluate((el) =>
      [el, ...el.querySelectorAll('*')]
        .filter((x) => x.scrollWidth > x.clientWidth + 1 && x.clientWidth > 0)
        .map((x) => x.outerHTML.slice(0, 120)),
    )
    expect(over).toEqual([])
  }
  await check()
  await shot(page, info, 'download-ja-320')
  await page.getByTestId('download-server').click()
  await expect(page.getByTestId('download-link').first()).toBeVisible()
  await check()
  expect(consoleErrors).toEqual([])
})
