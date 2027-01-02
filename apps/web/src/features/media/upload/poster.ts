/**
 * 동영상 포스터 생성(서버에는 ffmpeg가 없다). 업로드하는 기기가 첫 프레임을 이미지로 만들어 함께 올리고,
 * 서버가 이 이미지로 400px·1600px 썸네일을 만든다.
 * 규칙: 긴 변 1600px 이하, 2MiB 이하, WebP를 먼저 시도하고 브라우저가 WebP를 만들지 못하면 JPEG.
 */

export const POSTER_MAX_SIDE = 1600
export const POSTER_MAX_BYTES = 2 * 1024 * 1024
const LOAD_TIMEOUT_MS = 20_000
/** 한 형식에서 크기 한도를 넘으면 화질을 낮추고, 그래도 넘으면 가로세로를 줄인다 */
const QUALITIES = [0.85, 0.7, 0.55]
const SCALES = [1, 0.85, 0.7, 0.55, 0.4]

export type PosterMime = 'image/webp' | 'image/jpeg'

export interface Poster {
  blob: Blob
  mime: PosterMime
  width: number
  height: number
}

/** 이 브라우저가 동영상을 디코드하지 못하거나 이미지로 인코드하지 못했다 */
export class PosterError extends Error {
  constructor(message: string) {
    super(message)
    this.name = 'PosterError'
  }
}

/** 긴 변이 `max` 이하가 되도록 비율을 지켜 줄인다(키우지는 않는다) */
export function fitWithin(width: number, height: number, max = POSTER_MAX_SIDE) {
  const scale = Math.min(1, max / Math.max(width, height))
  return {
    width: Math.max(1, Math.round(width * scale)),
    height: Math.max(1, Math.round(height * scale)),
  }
}

function openFirstFrame(file: File): Promise<{ video: HTMLVideoElement; release: () => void }> {
  const url = URL.createObjectURL(file)
  const video = document.createElement('video')
  const release = () => {
    video.removeAttribute('src')
    video.load()
    URL.revokeObjectURL(url)
  }
  return new Promise((resolve, reject) => {
    const timer = window.setTimeout(() => {
      release()
      reject(new PosterError('video load timeout'))
    }, LOAD_TIMEOUT_MS)
    video.muted = true
    video.setAttribute('playsinline', '')
    video.preload = 'auto'
    video.onloadeddata = () => {
      window.clearTimeout(timer)
      if (video.videoWidth === 0 || video.videoHeight === 0) {
        release()
        reject(new PosterError('no video track'))
        return
      }
      resolve({ video, release })
    }
    video.onerror = () => {
      window.clearTimeout(timer)
      release()
      reject(new PosterError('video decode error'))
    }
    video.src = url
    video.load()
  })
}

function toBlob(canvas: HTMLCanvasElement, mime: PosterMime, quality: number) {
  return new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, mime, quality))
}

async function encode(video: HTMLVideoElement): Promise<Poster> {
  const base = fitWithin(video.videoWidth, video.videoHeight)
  const canvas = document.createElement('canvas')
  const ctx = canvas.getContext('2d')
  if (!ctx) throw new PosterError('canvas unavailable')
  for (const mime of ['image/webp', 'image/jpeg'] as const) {
    let supported = true
    for (const scale of SCALES) {
      const width = Math.max(1, Math.round(base.width * scale))
      const height = Math.max(1, Math.round(base.height * scale))
      canvas.width = width
      canvas.height = height
      ctx.drawImage(video, 0, 0, width, height)
      for (const q of QUALITIES) {
        const blob = await toBlob(canvas, mime, q)
        // 지원하지 않는 형식을 요청하면 브라우저는 PNG를 돌려주거나 null을 준다
        if (!blob || blob.type !== mime) {
          supported = false
          break
        }
        if (blob.size <= POSTER_MAX_BYTES) return { blob, mime, width, height }
      }
      if (!supported) break
    }
  }
  throw new PosterError('poster encode failed')
}

/** 동영상의 첫 프레임을 포스터 이미지로 만든다 */
export async function makePoster(file: File): Promise<Poster> {
  const { video, release } = await openFirstFrame(file)
  try {
    return await encode(video)
  } finally {
    release()
  }
}
