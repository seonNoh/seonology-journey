import { MAX_PHOTO_BYTES, MAX_VIDEO_BYTES } from '@/api/uploads'
import { UploadError } from './errors'

/** 서버가 받는 형식과 확장자. PDF는 사진으로 받지 않는다 */
const EXTENSIONS: Record<string, readonly string[]> = {
  'image/jpeg': ['jpg', 'jpeg'],
  'image/png': ['png'],
  'image/webp': ['webp'],
  'image/heic': ['heic'],
  'image/heif': ['heif'],
  'image/avif': ['avif'],
  'video/mp4': ['mp4'],
  'video/webm': ['webm'],
  'video/quicktime': ['mov'],
}

export const isVideo = (mime: string) => mime.startsWith('video/')

/** 브라우저가 HEIC처럼 모르는 형식은 `type`을 비워 두므로 확장자로 정한다 */
function mimeOf(file: File): string | undefined {
  const type = file.type.toLowerCase()
  if (type) return type in EXTENSIONS ? type : undefined
  const extension = file.name.split('.').pop()!.toLowerCase()
  return Object.keys(EXTENSIONS).find((mime) => EXTENSIONS[mime].includes(extension))
}

/** 보낼 MIME을 돌려준다. 서버가 거절할 파일은 읽기 전에 알린다 */
export function checkFile(file: File): string {
  const mime = mimeOf(file)
  if (!mime) throw new UploadError('type')
  if (file.size === 0) throw new UploadError('empty')
  if (isVideo(mime)) {
    if (file.size > MAX_VIDEO_BYTES) throw new UploadError('videoSize')
  } else if (file.size > MAX_PHOTO_BYTES) throw new UploadError('photoSize')
  return mime
}
