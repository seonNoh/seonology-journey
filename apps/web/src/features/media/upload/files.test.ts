import { createHash } from 'node:crypto'
import { describe, expect, it } from 'vitest'
import { digestBlob } from './digest'
import { UploadError } from './errors'
import { checkFile } from './fileType'

const MIB = 1024 ** 2
const fileOf = (name: string, type: string, size = 1) => {
  const file = new File(['x'], name, { type })
  Object.defineProperty(file, 'size', { value: size })
  return file
}
const reasonOf = (file: File) => {
  try {
    return checkFile(file)
  } catch (e) {
    return (e as UploadError).reason
  }
}

describe('파일 확인', () => {
  it('8MiB씩 나눠 읽어도 파일 전체의 SHA-256과 같다', async () => {
    const bytes = new Uint8Array(20 * MIB).map((_, i) => (i * 31 + (i >> 13)) % 251)
    const read: number[] = []
    const hex = await digestBlob(new Blob([bytes]), (n) => read.push(n / MIB))
    expect(hex).toBe(createHash('sha256').update(bytes).digest('hex'))
    expect(read).toEqual([8, 16, 20])
  })

  it.each([
    ['a.jpg', 'image/jpeg', 'image/jpeg'],
    ['a.heic', '', 'image/heic'],
    ['a.HEIF', '', 'image/heif'],
    ['a.avif', 'image/avif', 'image/avif'],
    ['a.MOV', '', 'video/quicktime'],
    ['a.webm', 'video/webm', 'video/webm'],
    ['a.pdf', 'application/pdf', 'type'],
    ['a.gif', 'image/gif', 'type'],
    ['a.jpg', 'text/plain', 'type'],
    ['이름뿐', '', 'type'],
  ])('%s(%s)의 형식은 %s', (name, type, expected) => {
    expect(reasonOf(fileOf(name, type))).toBe(expected)
  })

  it('사진은 200MiB, 동영상은 4GiB까지 받고 빈 파일은 거절한다', () => {
    expect(reasonOf(fileOf('a.jpg', 'image/jpeg', 200 * MIB))).toBe('image/jpeg')
    expect(reasonOf(fileOf('a.jpg', 'image/jpeg', 200 * MIB + 1))).toBe('photoSize')
    expect(reasonOf(fileOf('a.mp4', 'video/mp4', 4096 * MIB))).toBe('video/mp4')
    expect(reasonOf(fileOf('a.mp4', 'video/mp4', 4096 * MIB + 1))).toBe('videoSize')
    expect(reasonOf(fileOf('a.jpg', 'image/jpeg', 0))).toBe('empty')
  })
})
