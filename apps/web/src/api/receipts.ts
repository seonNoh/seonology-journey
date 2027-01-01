import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
  type QueryClient,
} from '@tanstack/react-query'
import { sha256Hex } from '@/lib/sha256'
import { api, ApiError, unwrap } from './client'
import { qk, qkAll } from './keys'
import { refreshTransactions } from './ledger'
import type {
  Receipt,
  ReceiptConfirmRequest,
  ReceiptFileInput,
  ReceiptPatchRequest,
  ReceiptReviewState,
  ReceiptScan,
  ReceiptScanCreated,
  ReceiptScanCreateRequest,
  ReceiptSource,
  ReviewKind,
  UploadTarget,
} from './types'
import { uuid7 } from './uuid7'

/**
 * 영수증, 가격 이력, 확인함의 조회와 저장. 첫 화면에 들어가지 않도록 `hooks.ts`에서 다시 내보내지 않는다.
 */

const refreshReceipts = (qc: QueryClient) =>
  Promise.all(
    [qk.receipts, qkAll.receiptScan, qkAll.review, qkAll.priceHistory, qkAll.ledgerSummary].map(
      (queryKey) => qc.invalidateQueries({ queryKey }),
    ),
  )

/* ───────── 등록과 인식 ───────── */

/** 서버가 받는 형식. 파일 선택 칸의 `accept`에 쓴다 */
export const RECEIPT_MIME_TYPES: readonly ReceiptFileInput['mime_type'][] = [
  'image/jpeg',
  'image/png',
  'image/webp',
  'application/pdf',
]

export const isReceiptFile = (file: File): boolean =>
  (RECEIPT_MIME_TYPES as readonly string[]).includes(file.type)

const createScan = (body: ReceiptScanCreateRequest): Promise<ReceiptScanCreated> =>
  unwrap(api.POST('/api/v1/receipt-scans', { body }))
const submitScan = (id: string): Promise<ReceiptScan> =>
  unwrap(api.POST('/api/v1/receipt-scans/{id}/submit', { params: { path: { id } } }))

/** 서명 주소로 파일을 올린다. 주소가 인증을 대신하므로 토큰을 붙이지 않는다 */
export async function putReceiptFile(target: UploadTarget, file: Blob): Promise<void> {
  let res: Response
  try {
    res = await fetch(target.url, { method: target.method, headers: target.headers, body: file })
  } catch (e) {
    throw new ApiError(0, 'NETWORK', e instanceof Error ? e.message : 'network error')
  }
  if (!res.ok) throw new ApiError(res.status, 'PROVIDER_UNAVAILABLE', `storage HTTP ${res.status}`)
}

export interface SendReceiptOptions {
  /** 스캔 ID(UUIDv7). 정하지 않으면 새로 만든다 */
  id?: string
  source: ReceiptSource
  visibility?: 'shared' | 'private'
  tripId?: string
  capturedAt?: Date
  /** 등록이 끝나 인식 상태를 조회할 수 있게 된 때. 파일은 이 뒤에 올린다 */
  onCreated?: (created: ReceiptScanCreated) => void
}

/** 파일을 순서대로 한 영수증의 쪽으로 등록하고, 모두 올린 뒤 인식을 시작한다 */
export async function sendReceipt(
  qc: QueryClient,
  files: readonly File[],
  options: SendReceiptOptions,
): Promise<ReceiptScanCreated> {
  if (files.length === 0 || !files.every(isReceiptFile))
    throw new ApiError(400, 'VALIDATION_FAILED', 'unsupported receipt file')
  const inputs = await Promise.all(
    files.map(async (file, i) => ({
      page: i + 1,
      mime_type: file.type as ReceiptFileInput['mime_type'],
      byte_size: file.size,
      sha256_hex: await sha256Hex(file),
    })),
  )
  const created = await createScan({
    id: options.id ?? uuid7(),
    source: options.source,
    visibility: options.visibility,
    trip_id: options.tripId,
    ...(options.capturedAt
      ? {
          captured_at: options.capturedAt.toISOString(),
          captured_tz: Intl.DateTimeFormat().resolvedOptions().timeZone,
        }
      : {}),
    files: inputs,
  })
  const { id } = created.scan
  qc.setQueryData(qk.receiptScan(id), created.scan)
  options.onCreated?.(created)
  try {
    for (const { page, target } of created.uploads) await putReceiptFile(target, files[page - 1])
    const scan = await submitScan(id)
    qc.setQueryData(qk.receiptScan(id), scan)
    return { ...created, scan }
  } finally {
    void refreshReceipts(qc)
  }
}

export function useSendReceipt() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ files, ...options }: SendReceiptOptions & { files: readonly File[] }) =>
      sendReceipt(qc, files, options),
  })
}

const POLL_MS = 3_000

/** 인식 상태. 신호(`/ws/v1/sync`)를 놓쳐도 끝난 것을 알도록 끝날 때까지 다시 읽는다 */
export function useReceiptScan(id: string | undefined) {
  return useQuery({
    queryKey: qk.receiptScan(id ?? ''),
    enabled: !!id,
    queryFn: () => unwrap(api.GET('/api/v1/receipt-scans/{id}', { params: { path: { id: id! } } })),
    refetchInterval: ({ state }) =>
      state.status === 'error' || state.data?.state === 'done' || state.data?.state === 'failed'
        ? false
        : POLL_MS,
  })
}

/** 단계별 요청. 한 번에 올릴 때는 `useSendReceipt`를 쓴다 */
export function useReceiptScanMutations() {
  const qc = useQueryClient()
  const saved = (scan: ReceiptScan) => {
    qc.setQueryData(qk.receiptScan(scan.id), scan)
    return refreshReceipts(qc)
  }
  return {
    create: useMutation({
      mutationFn: createScan,
      onSuccess: ({ scan }) => saved(scan),
    }),
    upload: useMutation({
      mutationFn: ({ target, file }: { target: UploadTarget; file: Blob }) =>
        putReceiptFile(target, file),
    }),
    submit: useMutation({ mutationFn: submitScan, onSuccess: saved }),
    /** 다시 인식한다 */
    retry: useMutation({
      mutationFn: (id: string) =>
        unwrap(api.POST('/api/v1/receipt-scans/{id}/retry', { params: { path: { id } } })),
      onSuccess: saved,
    }),
    /** 영수증을 휴지통으로 옮긴다 */
    remove: useMutation({
      mutationFn: (id: string) =>
        unwrap(api.DELETE('/api/v1/receipt-scans/{id}', { params: { path: { id } } })),
      onSuccess: (_d, id) => {
        // 지운 스캔을 다시 읽으면 404이다
        qc.removeQueries({ queryKey: qk.receiptScan(id) })
        return refreshReceipts(qc)
      },
    }),
  }
}

/* ───────── 영수증 ───────── */

export interface ReceiptFilters {
  state?: ReceiptReviewState
  trip?: string
  from?: string
  to?: string
}

export function useReceipts(filters: ReceiptFilters = {}, limit = 50) {
  return useInfiniteQuery({
    queryKey: qk.receiptList(filters, limit),
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      unwrap(
        api.GET('/api/v1/receipts', {
          params: { query: { ...filters, cursor: pageParam, limit } },
        }),
      ),
    getNextPageParam: (last) => last.nextCursor ?? undefined,
  })
}

/** `images[].url`은 기한이 있는 서명 주소이다. 그림을 받지 못하면 다시 조회한다 */
export function useReceipt(id: string | undefined) {
  return useQuery({
    queryKey: qk.receipt(id ?? ''),
    enabled: !!id,
    queryFn: () => unwrap(api.GET('/api/v1/receipts/{id}', { params: { path: { id: id! } } })),
  })
}

export function useReceiptMutations() {
  const qc = useQueryClient()
  const keep = (receipt: Receipt) =>
    qc.setQueryData<Receipt>(qk.receipt(receipt.id), (old) =>
      old && old.version > receipt.version ? old : receipt,
    )
  return {
    /** 품목을 보내면 전체를 바꾼다. 계산 검사는 응답의 `checks`에 있다 */
    patch: useMutation({
      mutationFn: ({ id, body }: { id: string; body: ReceiptPatchRequest }) =>
        unwrap(api.PATCH('/api/v1/receipts/{id}', { params: { path: { id } }, body })),
      onSuccess: (receipt) => {
        keep(receipt)
        return refreshReceipts(qc)
      },
    }),
    /** 확인하고 거래로 저장한다. `transaction_id`를 보내면 그 거래에 붙인다 */
    confirm: useMutation({
      mutationFn: ({ id, body }: { id: string; body: ReceiptConfirmRequest }) =>
        unwrap(api.POST('/api/v1/receipts/{id}/confirm', { params: { path: { id } }, body })),
      onSuccess: ({ receipt, transaction }) => {
        keep(receipt)
        qc.setQueryData(qk.transaction(transaction.id), transaction)
        return Promise.all([
          refreshReceipts(qc),
          refreshTransactions(qc),
          qc.invalidateQueries({ queryKey: qkAll.merchants }),
        ])
      },
    }),
    /** 가계부에서 제외한다 */
    reject: useMutation({
      mutationFn: ({ id, version }: { id: string; version: number }) =>
        unwrap(
          api.POST('/api/v1/receipts/{id}/reject', {
            params: { path: { id } },
            body: { version },
          }),
        ),
      onSuccess: (receipt) => {
        keep(receipt)
        return Promise.all([refreshReceipts(qc), refreshTransactions(qc)])
      },
    }),
  }
}

/* ───────── 가격 이력 ───────── */

export function usePriceHistory(q: string, limit = 20) {
  const query = q.trim()
  return useInfiniteQuery({
    queryKey: qk.priceHistory(query),
    enabled: query !== '',
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      unwrap(
        api.GET('/api/v1/receipt-items', {
          params: { query: { q: query, cursor: pageParam, limit } },
        }),
      ),
    getNextPageParam: (last) => last.nextCursor ?? undefined,
  })
}

/* ───────── 확인함 ───────── */

export interface ReviewFilters {
  kind?: ReviewKind
  /** 상대가 나에게 물어본 것만 */
  mine?: boolean
}

/** 종류별 남은 건수(`counts`)는 첫 쪽의 값을 쓴다 */
export function useReview(filters: ReviewFilters = {}, limit = 50) {
  return useInfiniteQuery({
    queryKey: qk.review(filters),
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      unwrap(
        api.GET('/api/v1/review', { params: { query: { ...filters, cursor: pageParam, limit } } }),
      ),
    getNextPageParam: (last) => last.nextCursor ?? undefined,
  })
}
