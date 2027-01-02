import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { expect, type APIRequestContext, type Page } from '@playwright/test'
import { mockStats, ongoingTripId } from './helpers'

/**
 * 시험용 동영상은 ffmpeg로 만든 실제 파일이다(`e2e/fixtures`).
 *   clip.webm          VP9 640x360 2초
 *   clip-vp9.mp4       VP9(MP4 컨테이너) 1280x720 2초
 *   clip-h264.mp4      H.264 1280x720 2초(디코드에 상용 코덱이 필요해 Google Chrome으로 시험한다)
 *   wide-4k.webm       VP9 3840x2160 1초
 *   tall-portrait.webm VP9 1080x1920 1초
 */
const DIR = resolve(import.meta.dirname, 'fixtures')

export function videoFile(name: string, mimeType: string) {
  return { name, mimeType, buffer: readFileSync(resolve(DIR, name)) }
}

export const POSTER_MAX_BYTES = 2 * 1024 * 1024

export interface PosterResult {
  poster: { mime?: string; size: number; width?: number; height?: number; sha256Matches: boolean }
  media: { size: number; sha256Matches: boolean }
}

/** 갤러리에서 동영상 하나를 올리고, 목 저장소가 받은 포스터와 원본을 돌려준다 */
export async function uploadVideo(
  page: Page,
  request: APIRequestContext,
  file: { name: string; mimeType: string; buffer: Buffer },
): Promise<PosterResult> {
  const id = await ongoingTripId(request)
  await page.goto(`/trips/${id}/gallery`)
  await expect(page.getByTestId('photo-item').first()).toBeVisible()
  const before = (await mockStats(request)).uploads.length
  await page.getByTestId('upload-input').setInputFiles(file)
  await expect(page.getByTestId('upload-tray')).toContainText('완료', { timeout: 30_000 })
  const { uploads, parts } = await mockStats(request)
  const added = uploads.slice(before)
  const poster = added.find((u) => u.kind === 'poster')
  const media = added.find((u) => u.kind === 'media')
  expect(poster, '포스터가 올라가야 한다').toBeTruthy()
  expect(media, '원본이 올라가야 한다').toBeTruthy()
  // 포스터를 먼저 보내고, 완료는 원본을 먼저 한다
  const roles = parts.filter((p) => p.mediaId === media!.mediaId).map((p) => p.role)
  expect(roles).toEqual(['poster', 'original'])
  expect(added.map((u) => u.kind)).toEqual(['media', 'poster'])
  return { poster: poster!, media: media! }
}

export interface NoPosterResult {
  poster: undefined
  media: { size: number; sha256Matches: boolean }
  /** 포스터의 업로드를 시작했는지 */
  sentPoster: boolean
}

/** 포스터를 만들지 못하는 동영상을 올리고, 포스터 없이 원본만 올라갔는지 돌려준다 */
export async function uploadVideoWithoutPoster(
  page: Page,
  request: APIRequestContext,
  file: { name: string; mimeType: string; buffer: Buffer },
): Promise<NoPosterResult> {
  const id = await ongoingTripId(request)
  await page.goto(`/trips/${id}/gallery`)
  await expect(page.getByTestId('photo-item').first()).toBeVisible()
  const before = (await mockStats(request)).uploads.length
  let started = 0
  page.on('request', (r) => {
    if (r.method() === 'POST' && r.url().endsWith('/api/v1/uploads')) started++
  })
  await page.getByTestId('upload-input').setInputFiles(file)
  await expect(page.getByTestId('upload-tray')).toContainText('완료', { timeout: 40_000 })
  const added = (await mockStats(request)).uploads.slice(before)
  expect(
    added.find((u) => u.kind === 'poster'),
    '포스터는 올라가지 않는다',
  ).toBeUndefined()
  const media = added.find((u) => u.kind === 'media')
  expect(media, '원본이 올라가야 한다').toBeTruthy()
  expect(started).toBeGreaterThan(0)
  return { poster: undefined, media: media!, sentPoster: started > 1 }
}

/** 방금 올린 동영상(`/files/up-` 썸네일)에 재생 표시가 있고 눌러서 재생되는지 */
export async function expectUploadedVideoPlays(page: Page): Promise<void> {
  const uploaded = page
    .getByTestId('photo-item')
    .filter({ has: page.locator('img[src*="/files/up-"]') })
  await expect(uploaded).toHaveCount(1)
  await expect(uploaded.getByTestId('video-badge')).toBeVisible()
  await uploaded.locator('button').click()
  const video = page.getByTestId('lightbox-video')
  await expect(video).toBeVisible()
  await expect(video).toHaveAttribute('poster', /\/files\/up-/)
  await expect
    .poll(
      () =>
        video.evaluate((v: HTMLVideoElement) => ({
          ok: !v.error && v.readyState >= 2,
          moved: v.currentTime > 0 || !v.paused || v.ended,
        })),
      { timeout: 15_000 },
    )
    .toEqual({ ok: true, moved: true })
}

/** 썸네일이 없는 동영상: 동영상 기호 타일로 보이고, 눌러서 재생된다(포스터 없이 열린다) */
export async function expectNoThumbVideoPlays(page: Page): Promise<void> {
  const tiles = page.getByTestId('photo-item').filter({ has: page.getByTestId('video-tile') })
  await expect(tiles).toHaveCount(1)
  await expect(tiles.getByTestId('video-badge')).toBeVisible()
  await expect(tiles.locator('img')).toHaveCount(0)
  await tiles.locator('button').click()
  const video = page.getByTestId('lightbox-video')
  await expect(video).toBeVisible()
  await expect(video).not.toHaveAttribute('poster', /.+/)
  await expect
    .poll(
      () =>
        video.evaluate((v: HTMLVideoElement) => ({
          ok: !v.error && v.readyState >= 2,
          moved: v.currentTime > 0 || !v.paused || v.ended,
        })),
      { timeout: 15_000 },
    )
    .toEqual({ ok: true, moved: true })
}
