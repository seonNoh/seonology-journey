import { bad, page, route } from '../http'
import { changed, created, find, list, newId, transactionOut } from '../ledger'
import {
  confirmReceipt,
  filesOf,
  newScan,
  patchReceipt,
  priceHistory,
  receiptOut,
  rejectReceipt,
  sameFileReceipts,
  scanOut,
  startReading,
} from '../receipts'
import { store, type Rec } from '../store'
import { nowIso } from '../util'

const MAX_BYTES = 20 * 1024 * 1024
const UPLOAD_MS = 15 * 60_000

// ───────── 등록과 인식 상태 ─────────
route('POST', '/api/v1/receipt-scans', 'createReceiptScan', (c) => {
  const b = c.body
  const pages = b.files.map((f: Rec) => f.page).sort((x: number, y: number) => x - y)
  if (pages.length < 1 || pages.length > 20 || pages.some((p: number, i: number) => p !== i + 1))
    throw bad('쪽 번호는 1부터 차례로 20쪽까지입니다.')
  if (b.files.some((f: Rec) => f.byte_size < 1 || f.byte_size > MAX_BYTES))
    throw bad('파일은 20MiB 이하여야 합니다.')
  if (b.trip_id && !store.trips.has(b.trip_id)) throw bad('여행이 없습니다.')
  newId('receipt_scan', b.id)
  const scan = newScan(b, c.user)
  store.receiptFiles.set(
    scan.id,
    b.files.map((f: Rec) => ({ ...f })),
  )
  created('receipt_scan', scan)
  return {
    status: 201,
    body: {
      scan: scanOut(scan, c.user),
      uploads: b.files.map((f: Rec) => ({
        page: f.page,
        target: {
          url: `${c.origin}/__upload-receipt/${scan.id}/${f.page}`,
          method: 'PUT',
          headers: { 'Content-Type': f.mime_type },
          expires_at: new Date(Date.now() + UPLOAD_MS).toISOString(),
        },
      })),
      duplicate_receipt_ids: sameFileReceipts(
        b.files.map((f: Rec) => f.sha256_hex),
        c.user,
        scan.id,
      ).map((r) => r.id),
    },
  }
})

route('GET', '/api/v1/receipt-scans/{id}', 'getReceiptScan', (c) => ({
  status: 200,
  body: scanOut(find('receipt_scan', c.params.id!, c.user), c.user),
}))

/** 영수증만 휴지통으로 옮긴다. 이미 저장한 거래는 남는다 */
route('DELETE', '/api/v1/receipt-scans/{id}', 'deleteReceiptScan', (c) => {
  const scan = find('receipt_scan', c.params.id!, c.user)
  for (const r of list('receipt', c.user).filter((x) => x.scan_id === scan.id)) {
    changed('receipt', r, () => (r.deleted_at = nowIso()))
    const t = store.transactions.get(r.transaction_id)
    if (t) changed('transaction', t, () => {})
  }
  changed('receipt_scan', scan, () => (scan.deleted_at = nowIso()))
  return { status: 204 }
})

route('POST', '/api/v1/receipt-scans/{id}/submit', 'submitReceiptScan', (c) => {
  const scan = find('receipt_scan', c.params.id!, c.user)
  if (scan.state === 'uploading') {
    if (filesOf(scan.id).some((f) => !f.bytes)) throw bad('아직 올리지 않은 쪽이 있습니다.')
    startReading(scan, c.user)
  }
  return { status: 202, body: scanOut(scan, c.user) }
})

route('POST', '/api/v1/receipt-scans/{id}/retry', 'retryReceiptScan', (c) => {
  const scan = find('receipt_scan', c.params.id!, c.user)
  if (scan.state === 'uploading') throw bad('업로드를 마친 뒤 다시 인식할 수 있습니다.')
  if (scan.state === 'failed' || scan.state === 'done') startReading(scan, c.user)
  return { status: 202, body: scanOut(scan, c.user) }
})

// ───────── 영수증 ─────────
route('GET', '/api/v1/receipts', 'listReceipts', (c) => {
  const q = c.query
  const [state, tripId, from, to] = ['state', 'trip', 'from', 'to'].map((k) => q.get(k))
  const rows = list('receipt', c.user)
    .filter(
      (r) =>
        (!state || r.review_state === state) &&
        (!tripId ||
          (store.transactions.get(r.transaction_id)?.trip_id ??
            store.receiptScans.get(r.scan_id)?.trip_id) === tripId) &&
        (!from || (r.issued_on ?? '') >= from) &&
        (!to || (r.issued_on ?? '9999') <= to),
    )
    .sort(
      (a, b) => (b.issued_on ?? '').localeCompare(a.issued_on ?? '') || b.id.localeCompare(a.id),
    )
  return page(
    rows.map((r) => receiptOut(r, c.user)),
    q,
  )
})

route('GET', '/api/v1/receipts/{id}', 'getReceipt', (c) => ({
  status: 200,
  body: receiptOut(find('receipt', c.params.id!, c.user), c.user),
}))

route('PATCH', '/api/v1/receipts/{id}', 'patchReceipt', (c) => {
  const r = find('receipt', c.params.id!, c.user)
  return { status: 200, body: receiptOut(patchReceipt(r, c.body, c.user), c.user) }
})

route('POST', '/api/v1/receipts/{id}/confirm', 'confirmReceipt', (c) => {
  const r = find('receipt', c.params.id!, c.user)
  const t = confirmReceipt(r, c.body, c.user)
  return {
    status: 200,
    body: { receipt: receiptOut(r, c.user), transaction: transactionOut(t, c.user), visit: null },
  }
})

route('POST', '/api/v1/receipts/{id}/reject', 'rejectReceipt', (c) => {
  const r = find('receipt', c.params.id!, c.user)
  return { status: 200, body: receiptOut(rejectReceipt(r, c.body.version, c.user), c.user) }
})

route('GET', '/api/v1/receipt-items', 'searchReceiptItems', (c) => {
  const q = (c.query.get('q') ?? '').trim()
  if (!q) throw bad('q가 필요합니다.')
  return page(priceHistory(q), c.query)
})
