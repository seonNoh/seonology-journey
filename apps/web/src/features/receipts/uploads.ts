import { useSyncExternalStore } from 'react'
import type { QueryClient } from '@tanstack/react-query'
import { api, ApiError, unwrap, type ApiErrorCode } from '@/api/client'
import { qk, qkAll } from '@/api/keys'
import type { ReceiptScanCreated, UploadTarget } from '@/api/types'
import { uuid7 } from '@/api/uuid7'
import { sha256Hex } from '@/lib/sha256'
import { isPdf, toUploadable, UnreadableImageError } from './files'

/**
 * 올리는 중인 영수증. 화면을 옮겨도 전송과 진행률이 남도록 화면 밖에 둔다.
 * 등록 → 쪽마다 서명 주소로 PUT → 인식 시작. 이미 등록한 파일이면 올리기 전에 멈추고 묻는다.
 */

export type UploadPhase = 'preparing' | 'duplicate' | 'uploading' | 'sent' | 'error'

export interface UploadJob {
  key: string
  names: string[]
  phase: UploadPhase
  sentBytes: number
  totalBytes: number
  /** 등록을 마친 뒤의 스캔 ID */
  scanId?: string
  /** 같은 파일로 등록한 영수증 */
  duplicates: string[]
  /** `error`의 코드. 열지 못한 사진은 UNREADABLE */
  error?: ApiErrorCode | 'UNREADABLE'
}

interface Work {
  qc: QueryClient
  files: File[]
  visibility: 'shared' | 'private'
  created?: ReceiptScanCreated
  ready?: File[]
}

let jobs: readonly UploadJob[] = []
const work = new Map<string, Work>()
const listeners = new Set<() => void>()

function set(next: readonly UploadJob[]) {
  jobs = next
  listeners.forEach((l) => l())
}
const update = (key: string, patch: Partial<UploadJob>) =>
  set(jobs.map((j) => (j.key === key ? { ...j, ...patch } : j)))

export function useUploads(): readonly UploadJob[] {
  return useSyncExternalStore(
    (l) => {
      listeners.add(l)
      return () => listeners.delete(l)
    },
    () => jobs,
  )
}

/** `fetch`는 보낸 양을 알려 주지 않아 XHR을 쓴다. 주소가 인증을 대신하므로 토큰을 붙이지 않는다 */
export function putWithProgress(
  target: UploadTarget,
  file: Blob,
  onProgress: (sent: number) => void,
): Promise<void> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    xhr.open(target.method, target.url)
    for (const [k, v] of Object.entries(target.headers)) xhr.setRequestHeader(k, v)
    xhr.upload.onprogress = (e) => onProgress(Math.min(e.loaded, file.size))
    xhr.onload = () => {
      if (xhr.status < 200 || xhr.status >= 300)
        return reject(new ApiError(xhr.status, 'PROVIDER_UNAVAILABLE', `storage ${xhr.status}`))
      onProgress(file.size)
      resolve()
    }
    xhr.onerror = () => reject(new ApiError(0, 'NETWORK', 'network error'))
    xhr.send(file)
  })
}

const refresh = (qc: QueryClient) =>
  Promise.all(
    [qk.receipts, qkAll.review, qkAll.ledgerSummary].map((queryKey) =>
      qc.invalidateQueries({ queryKey }),
    ),
  )

async function prepare(key: string, w: Work): Promise<void> {
  update(key, { phase: 'preparing', error: undefined, sentBytes: 0 })
  w.ready = []
  for (const f of w.files) w.ready.push(await toUploadable(f))
  const files = await Promise.all(
    w.ready.map(async (f, i) => ({
      page: i + 1,
      mime_type: f.type as 'image/jpeg' | 'image/png' | 'image/webp' | 'application/pdf',
      byte_size: f.size,
      sha256_hex: await sha256Hex(f),
    })),
  )
  w.created = await unwrap(
    api.POST('/api/v1/receipt-scans', {
      body: {
        id: uuid7(),
        source: 'web',
        visibility: w.visibility,
        // 받은 PDF의 수정 시각은 산 시각과 관계가 없다
        ...(w.ready.some(isPdf)
          ? {}
          : {
              captured_at: new Date(w.ready[0].lastModified).toISOString(),
              captured_tz: Intl.DateTimeFormat().resolvedOptions().timeZone,
            }),
        files,
      },
    }),
  )
  update(key, {
    scanId: w.created.scan.id,
    duplicates: w.created.duplicate_receipt_ids,
    totalBytes: files.reduce((sum, f) => sum + f.byte_size, 0),
  })
}

async function send(key: string, w: Work): Promise<void> {
  const { created, ready } = w
  if (!created || !ready) return
  update(key, { phase: 'uploading' })
  let before = 0
  for (const { page, target } of created.uploads) {
    const file = ready[page - 1]
    await putWithProgress(target, file, (sent) => update(key, { sentBytes: before + sent }))
    before += file.size
  }
  const { id } = created.scan
  const scan = await unwrap(
    api.POST('/api/v1/receipt-scans/{id}/submit', { params: { path: { id } } }),
  )
  w.qc.setQueryData(qk.receiptScan(id), scan)
  work.delete(key)
  update(key, { phase: 'sent' })
  void refresh(w.qc)
}

async function guard(key: string, step: () => Promise<void>): Promise<void> {
  try {
    await step()
  } catch (e) {
    const error =
      e instanceof UnreadableImageError ? 'UNREADABLE' : e instanceof ApiError ? e.code : 'INTERNAL'
    update(key, { phase: 'error', error })
  }
}

const start = (key: string, w: Work) =>
  guard(key, async () => {
    await prepare(key, w)
    if (w.created!.duplicate_receipt_ids.length > 0) update(key, { phase: 'duplicate' })
    else await send(key, w)
  })

/** 올리지 못한 스캔을 서버에 남기지 않는다. 지우지 못해도 다음 일을 막지 않는다 */
async function discard(w: Work): Promise<void> {
  if (!w.created) return
  const { id } = w.created.scan
  w.created = undefined
  await unwrap(api.DELETE('/api/v1/receipt-scans/{id}', { params: { path: { id } } })).catch(
    () => {},
  )
}

/** 묶음마다 영수증 하나로 등록해 순서대로 올린다 */
export async function uploadReceipts(
  qc: QueryClient,
  groups: readonly File[][],
  visibility: 'shared' | 'private',
): Promise<void> {
  const added = groups.map((files) => {
    const key = uuid7()
    const w: Work = { qc, files, visibility }
    work.set(key, w)
    const job: UploadJob = {
      key,
      names: files.map((f) => f.name),
      phase: 'preparing',
      sentBytes: 0,
      totalBytes: files.reduce((sum, f) => sum + f.size, 0),
      duplicates: [],
    }
    return { key, w, job }
  })
  set([...jobs, ...added.map((a) => a.job)])
  for (const { key, w } of added) if (work.has(key)) await start(key, w)
}

/** 이미 등록한 파일이어도 올린다 */
export function continueUpload(key: string): Promise<void> {
  const w = work.get(key)
  return w ? guard(key, () => send(key, w)) : Promise.resolve()
}

/** 처음부터 다시 올린다. 서명 주소는 기한이 지났을 수 있다 */
export async function retryUpload(key: string): Promise<void> {
  const w = work.get(key)
  if (!w) return
  update(key, { phase: 'preparing', error: undefined, sentBytes: 0 })
  await discard(w)
  await start(key, w)
}

/** 목록에서 뺀다. 아직 보내지 않은 영수증은 등록도 취소한다 */
export function dismissUpload(key: string): void {
  const w = work.get(key)
  work.delete(key)
  set(jobs.filter((j) => j.key !== key))
  if (w) void discard(w)
}

/** 다시 읽기를 시작한 스캔의 상태도 올린 영수증과 같은 자리에 보인다 */
export function watchScan(scanId: string): void {
  if (jobs.some((j) => j.scanId === scanId)) return
  set([
    ...jobs,
    {
      key: uuid7(),
      names: [],
      phase: 'sent',
      sentBytes: 0,
      totalBytes: 0,
      scanId,
      duplicates: [],
    },
  ])
}

/** 시험용. 화면 밖에 남은 상태를 지운다 */
export function resetUploads(): void {
  work.clear()
  set([])
}
