import { createSHA256 } from 'hash-wasm'

const CHUNK = 8 * 1024 ** 2

/** 8MiB씩 읽어 계산하므로 큰 동영상도 메모리에 모두 올리지 않는다 */
export async function digestBlob(blob: Blob, onProgress: (read: number) => void): Promise<string> {
  const hash = await createSHA256()
  hash.init()
  for (let start = 0; start < blob.size; start += CHUNK) {
    const end = Math.min(start + CHUNK, blob.size)
    hash.update(new Uint8Array(await blob.slice(start, end).arrayBuffer()))
    onProgress(end)
  }
  return hash.digest('hex')
}
