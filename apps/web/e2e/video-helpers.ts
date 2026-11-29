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
  const added = (await mockStats(request)).uploads.slice(before)
  const poster = added.find((u) => u.kind === 'poster')
  const media = added.find((u) => u.kind === 'media')
  expect(poster, '포스터가 올라가야 한다').toBeTruthy()
  expect(media, '원본이 올라가야 한다').toBeTruthy()
  return { poster: poster!, media: media! }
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
