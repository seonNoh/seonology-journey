import { isReceiptFile, RECEIPT_MIME_TYPES } from '@/api/receipts'

/** 한 번에 올리는 사진의 최대 장수 */
export const MAX_IMAGES = 10

/** 서버는 받지 않지만 이 브라우저가 열 수 있으면 JPEG로 바꿔 보내는 형식 */
const CONVERTED: Record<string, string> = {
  heic: 'image/heic',
  heif: 'image/heif',
  avif: 'image/avif',
}

export const RECEIPT_ACCEPT = [
  ...RECEIPT_MIME_TYPES,
  ...Object.values(CONVERTED),
  // 윈도우는 HEIC의 형식을 비워 두므로 확장자도 적는다
  ...Object.keys(CONVERTED).map((ext) => `.${ext}`),
].join(',')

const needsConversion = (f: File) =>
  Object.values(CONVERTED).includes(f.type) ||
  (f.type === '' && (f.name.split('.').pop()?.toLowerCase() ?? '') in CONVERTED)

export const isPdf = (f: File) => f.type === 'application/pdf'

export interface Picked {
  images: File[]
  pdfs: File[]
  /** 받을 수 없는 형식이나 빈 파일의 이름 */
  rejected: string[]
}

export function pickFiles(files: Iterable<File>): Picked {
  const out: Picked = { images: [], pdfs: [], rejected: [] }
  for (const f of files) {
    if (f.size === 0 || !(isReceiptFile(f) || needsConversion(f))) out.rejected.push(f.name)
    else (isPdf(f) ? out.pdfs : out.images).push(f)
  }
  return out
}

/** PDF는 파일마다, 사진은 고른 방식대로 영수증을 나눈다 */
export function groupFiles({ images, pdfs }: Picked, together: boolean): File[][] {
  const photos = together && images.length > 0 ? [images] : images.map((f) => [f])
  return [...photos, ...pdfs.map((f) => [f])]
}

/** 이 브라우저가 열지 못한 사진 */
export class UnreadableImageError extends Error {}

/** 인식에 쓰는 크기(문서 04 「인식 요청」)로 줄인 JPEG. 방향 정보도 적용된다 */
const LONG_SIDE = 2400

export async function toUploadable(file: File): Promise<File> {
  if (!needsConversion(file)) return file
  let bitmap: ImageBitmap
  try {
    bitmap = await createImageBitmap(file)
  } catch {
    throw new UnreadableImageError(file.name)
  }
  try {
    const scale = Math.min(1, LONG_SIDE / Math.max(bitmap.width, bitmap.height))
    const canvas = document.createElement('canvas')
    canvas.width = Math.round(bitmap.width * scale)
    canvas.height = Math.round(bitmap.height * scale)
    canvas.getContext('2d')?.drawImage(bitmap, 0, 0, canvas.width, canvas.height)
    const blob = await new Promise<Blob | null>((done) => canvas.toBlob(done, 'image/jpeg', 0.85))
    if (!blob) throw new UnreadableImageError(file.name)
    return new File([blob], file.name.replace(/\.\w+$/, '') + '.jpg', {
      type: 'image/jpeg',
      lastModified: file.lastModified,
    })
  } finally {
    bitmap.close()
  }
}
