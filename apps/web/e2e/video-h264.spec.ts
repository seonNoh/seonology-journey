import { expect, test } from '@playwright/test'
import { expectContractClean, login, resetMock } from './helpers'
import { expectUploadedVideoPlays, POSTER_MAX_BYTES, uploadVideo, videoFile } from './video-helpers'

/** H.264 MP4는 상용 코덱이 필요하다. Playwright가 받은 Chromium에는 없어 설치된 Google Chrome으로 시험한다 */
test('동영상 업로드(H.264 MP4): 포스터를 만들어 올리고 갤러리에서 재생한다', async ({
  page,
  request,
}) => {
  await resetMock(request)
  await login(page, 'x509')
  const r = await uploadVideo(page, request, videoFile('clip-h264.mp4', 'video/mp4'))
  expect(r.poster).toMatchObject({
    mime: 'image/webp',
    width: 1280,
    height: 720,
    sha256Matches: true,
  })
  expect(r.poster.size).toBeLessThanOrEqual(POSTER_MAX_BYTES)
  expect(r.media.sha256Matches).toBe(true)
  await expectUploadedVideoPlays(page)
  await expectContractClean(request)
})
