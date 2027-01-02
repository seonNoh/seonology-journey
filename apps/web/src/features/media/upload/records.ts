/**
 * 끝나지 않은 업로드의 기록(IndexedDB). 새로고침한 뒤 같은 파일을 고르면 남은 조각만 보낸다.
 * IndexedDB를 쓸 수 없는 브라우저에서도 올리기는 되어야 하므로 오류는 모두 기록이 없는 것으로 본다.
 */
export interface UploadRecord {
  /** 업로드 번호 */
  id: string
  media_id: string
  tripId: string
  name: string
  size: number
  lastModified: number
  sha256: string
  createdAt: number
  /** 아직 완료하지 않은 포스터의 업로드 번호 */
  posterId?: string
}

const DB = 'journey-uploads'
const STORE = 'files'
/** 서버는 3일 동안 완료하지 않은 업로드를 취소한다 */
const KEEP_MS = 3 * 24 * 3600_000

const settled = <T>(request: IDBRequest<T>) =>
  new Promise<T>((resolve, reject) => {
    request.onsuccess = () => resolve(request.result)
    request.onerror = () => reject(request.error)
  })

let opening: Promise<IDBDatabase> | null = null

function open(): Promise<IDBDatabase> {
  opening ??= (async () => {
    const request = indexedDB.open(DB, 1)
    request.onupgradeneeded = () => request.result.createObjectStore(STORE, { keyPath: 'id' })
    const db = await settled(request)
    db.onclose = () => (opening = null)
    return db
  })().catch((e: unknown) => {
    opening = null
    throw e
  })
  return opening
}

async function run<T>(
  mode: IDBTransactionMode,
  request: (store: IDBObjectStore) => IDBRequest<T>,
): Promise<T | undefined> {
  try {
    return await settled(request((await open()).transaction(STORE, mode).objectStore(STORE)))
  } catch {
    return undefined
  }
}

export const saveRecord = (record: UploadRecord) => run('readwrite', (s) => s.put(record))
export const removeRecord = (id: string) => run('readwrite', (s) => s.delete(id))

type FileIdentity = Pick<UploadRecord, 'tripId' | 'name' | 'size' | 'lastModified' | 'sha256'>

/**
 * 이 파일의 끝나지 않은 업로드를 찾는다. 이름, 크기, 수정 시각이 같아도 내용이 다를 수 있으므로
 * `sha256`은 저장한 값이 아니라 방금 다시 계산한 값이어야 한다.
 */
export async function findRecord(file: FileIdentity): Promise<UploadRecord | undefined> {
  const all = (await run<UploadRecord[]>('readonly', (s) => s.getAll())) ?? []
  const expired = all.filter((r) => Date.now() - r.createdAt > KEEP_MS)
  await Promise.all(expired.map((r) => removeRecord(r.id)))
  return all.find(
    (r) =>
      !expired.includes(r) &&
      r.tripId === file.tripId &&
      r.name === file.name &&
      r.size === file.size &&
      r.lastModified === file.lastModified &&
      r.sha256 === file.sha256,
  )
}
