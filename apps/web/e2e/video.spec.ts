import { expect, test } from '@playwright/test'
import { expectContractClean, login, ongoingTripId, resetMock, shot } from './helpers'
import {
  expectNoThumbVideoPlays,
  expectUploadedVideoPlays,
  POSTER_MAX_BYTES,
  uploadVideo,
  uploadVideoWithoutPoster,
  videoFile,
} from './video-helpers'

test.beforeEach(async ({ page, request }) => {
  await resetMock(request)
  await login(page, 'x509')
})

test('동영상 업로드(webm): 첫 프레임 WebP 포스터를 만들어 올리고, 갤러리에서 눌러 재생한다', async ({
  page,
  request,
}, info) => {
  const r = await uploadVideo(page, request, videoFile('clip.webm', 'video/webm'))
  expect(r.media.sha256Matches).toBe(true)
  expect(r.poster).toMatchObject({
    mime: 'image/webp',
    sha256Matches: true,
    width: 640,
    height: 360,
  })
  expect(r.poster.size).toBeLessThanOrEqual(POSTER_MAX_BYTES)
  await expectUploadedVideoPlays(page)
  await shot(page, info, 'gallery-video-playing')
  await expectContractClean(request)
})

test('동영상 업로드(MP4 컨테이너, VP9): 원본 크기가 작으면 키우지 않는다', async ({
  page,
  request,
}) => {
  const r = await uploadVideo(page, request, videoFile('clip-vp9.mp4', 'video/mp4'))
  expect(r.poster).toMatchObject({ mime: 'image/webp', width: 1280, height: 720 })
  expect(r.media.sha256Matches).toBe(true)
  await expectUploadedVideoPlays(page)
  await expectContractClean(request)
})

test('동영상 업로드: 긴 변을 1600px 이하로 줄이고 비율을 지킨다(가로 4K, 세로)', async ({
  page,
  request,
}) => {
  const wide = await uploadVideo(page, request, videoFile('wide-4k.webm', 'video/webm'))
  expect(wide.poster).toMatchObject({ mime: 'image/webp', width: 1600, height: 900 })
  expect(wide.poster.size).toBeLessThanOrEqual(POSTER_MAX_BYTES)

  const tall = await uploadVideo(page, request, videoFile('tall-portrait.webm', 'video/webm'))
  expect(tall.poster).toMatchObject({ mime: 'image/webp', width: 900, height: 1600 })
  await expectContractClean(request)
})

test('동영상 업로드: 2MiB를 넘으면 화질을 낮추고, 그래도 넘으면 크기를 줄인다', async ({
  page,
  request,
}) => {
  // 화질 0.85에서만 한도를 넘는 것으로 가장한다
  await page.addInitScript(() => {
    const w = window as unknown as { __blobCalls: { type: string; q: number; w: number }[] }
    w.__blobCalls = []
    const orig = HTMLCanvasElement.prototype.toBlob
    HTMLCanvasElement.prototype.toBlob = function (cb, type, q) {
      w.__blobCalls.push({ type: type!, q: q as number, w: this.width })
      orig.call(
        this,
        (blob) =>
          cb(
            (q as number) >= 0.85
              ? new Blob([new Uint8Array(3 * 1024 * 1024)], { type: type! })
              : blob,
          ),
        type,
        q,
      )
    }
  })
  const quality = await uploadVideo(page, request, videoFile('clip.webm', 'video/webm'))
  expect(quality.poster).toMatchObject({ mime: 'image/webp', width: 640, height: 360 })
  expect(quality.poster.size).toBeLessThanOrEqual(POSTER_MAX_BYTES)
  const calls = await page.evaluate(
    () => (window as unknown as { __blobCalls: { q: number }[] }).__blobCalls,
  )
  expect(calls.map((c) => c.q)).toEqual([0.85, 0.7])
})

test('동영상 업로드: 어떤 화질로도 한도를 넘는 큰 프레임은 가로세로를 줄여 맞춘다', async ({
  page,
  request,
}) => {
  // 폭이 800px 이상이면 어떤 화질에서도 한도를 넘는 것으로 가장한다
  await page.addInitScript(() => {
    const orig = HTMLCanvasElement.prototype.toBlob
    HTMLCanvasElement.prototype.toBlob = function (cb, type, q) {
      orig.call(
        this,
        (blob) =>
          cb(
            this.width >= 800 ? new Blob([new Uint8Array(3 * 1024 * 1024)], { type: type! }) : blob,
          ),
        type,
        q,
      )
    }
  })
  const r = await uploadVideo(page, request, videoFile('wide-4k.webm', 'video/webm'))
  expect(r.poster.size).toBeLessThanOrEqual(POSTER_MAX_BYTES)
  expect(r.poster.width).toBe(640) // 1600 -> 1360 -> 1120 -> 880 -> 640
  expect(r.poster.height).toBe(360)
})

test('동영상 업로드: WebP를 만들지 못하는 브라우저는 JPEG 포스터를 올린다', async ({
  page,
  request,
}) => {
  // Safari처럼 WebP를 요청하면 PNG를 돌려주는 브라우저를 가장한다
  await page.addInitScript(() => {
    const orig = HTMLCanvasElement.prototype.toBlob
    HTMLCanvasElement.prototype.toBlob = function (cb, type, q) {
      orig.call(this, cb, type === 'image/webp' ? 'image/png' : type, q)
    }
  })
  const r = await uploadVideo(page, request, videoFile('clip.webm', 'video/webm'))
  expect(r.poster).toMatchObject({
    mime: 'image/jpeg',
    width: 640,
    height: 360,
    sha256Matches: true,
  })
  expect(r.poster.size).toBeLessThanOrEqual(POSTER_MAX_BYTES)
  await expectUploadedVideoPlays(page)
  await expectContractClean(request)
})

test('동영상 업로드: 포스터를 인코드하지 못하면 포스터 없이 올리고, 동영상 타일을 눌러 재생한다', async ({
  page,
  request,
}, info) => {
  // WebP도 JPEG도 만들지 못하는 브라우저를 가장한다(toBlob이 null을 돌려준다)
  await page.addInitScript(() => {
    HTMLCanvasElement.prototype.toBlob = function (cb) {
      cb(null)
    }
  })
  const r = await uploadVideoWithoutPoster(page, request, videoFile('clip.webm', 'video/webm'))
  expect(r.sentPoster).toBe(false)
  expect(r.media.sha256Matches).toBe(true)
  // 안내 문구를 내지 않는다
  await expect(page.getByTestId('toast').filter({ hasText: '미리보기' })).toHaveCount(0)
  await shot(page, info, 'gallery-video-no-thumb', { fullPage: false })
  await expectNoThumbVideoPlays(page)
  await expectContractClean(request)
})

test('동영상 업로드: 디코드할 수 없는 파일도 막지 않고 포스터 없이 올린다', async ({
  page,
  request,
}) => {
  const r = await uploadVideoWithoutPoster(page, request, {
    name: 'broken.mp4',
    mimeType: 'video/mp4',
    buffer: Buffer.from('이것은 동영상이 아닙니다'),
  })
  expect(r.sentPoster).toBe(false)
  await expect(page.getByTestId('toast').filter({ hasText: '올릴 수 없습니다' })).toHaveCount(0)
  await expect(
    page.getByTestId('photo-item').filter({ has: page.getByTestId('video-tile') }),
  ).toHaveCount(1)
  await expectContractClean(request)
})

test('갤러리: 동영상 썸네일에 재생 표시가 있고 눌러서 재생한다(시드 동영상)', async ({
  page,
  request,
}, info) => {
  const id = await ongoingTripId(request)
  await page.goto(`/trips/${id}/gallery`)
  const badges = page.getByTestId('video-badge')
  await expect(badges).toHaveCount(1)
  await shot(page, info, 'gallery-video-badge', { fullPage: false })
  await badges.locator('xpath=ancestor::button').click()
  const video = page.getByTestId('lightbox-video')
  await expect(video).toBeVisible()
  await expect
    .poll(() =>
      video.evaluate(
        (v: HTMLVideoElement) => !v.error && v.readyState >= 2 && (v.currentTime > 0 || !v.paused),
      ),
    )
    .toBe(true)
  await expectContractClean(request)
})
