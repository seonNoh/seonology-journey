import { page, route } from '../http'
import { list, transactionOut } from '../ledger'
import { firstImage } from '../receipts'
import { store, subOf, type Rec } from '../store'

/** 확인함. 결제 수집(6단계)과 방문(4단계)은 아직 없다 */

const OPEN = ['needs_review', 'total_only']
const KINDS = ['receipt', 'receipt_failed', 'booking', 'transaction']
/** 이보다 오래 읽고 있는 영수증은 인식 실패로 본다 */
const STUCK_MS = 10 * 60_000

const base = (kind: string, row: Rec, over: Rec): Rec => ({
  kind,
  id: row.id,
  title: '',
  subtitle: null,
  amount: null,
  occurred_at: null,
  image_url: null,
  category_ids: [],
  reviewer_sub: null,
  version: row.version,
  created_at: row.created_at,
  ...over,
})

function reviewItems(user: string): Rec[] {
  const receipts = list('receipt', user).filter((r) => OPEN.includes(r.review_state))
  const scans = list('receipt_scan', user)
  const stuck = (s: Rec) =>
    ['queued', 'reading'].includes(s.state) && Date.now() - Date.parse(s.updated_at) > STUCK_MS
  // 품목만 확인할 거래는 영수증으로 한 번만 보인다
  const covered = new Set(receipts.map((r) => r.transaction_id))
  return [
    ...receipts.map((r) =>
      base('receipt', r, {
        title: r.merchant_name ?? '',
        subtitle: r.merchant_ko,
        amount:
          r.total_minor === null || !r.currency
            ? null
            : { minor: r.total_minor, currency: r.currency },
        occurred_at: r.issued_at,
        image_url: firstImage(r.scan_id),
        category_ids: [...new Set(r.items.map((i: Rec) => i.category_id).filter(Boolean))],
      }),
    ),
    ...scans
      .filter((s) => s.state === 'failed' || stuck(s))
      .map((s) =>
        base('receipt_failed', s, {
          subtitle: s.failure_code,
          occurred_at: s.captured_at,
          image_url: firstImage(s.id),
        }),
      ),
    ...scans
      .filter((s) => s.state === 'done' && s.doc_type === 'booking')
      .map((s) =>
        base('booking', s, {
          title: s.booking?.title ?? '',
          occurred_at: s.captured_at,
          image_url: firstImage(s.id),
        }),
      ),
    ...list('transaction', user)
      .filter(
        (t) =>
          (t.review_state === 'needs_review' || t.status === 'pending') &&
          t.status !== 'voided' &&
          !covered.has(t.id),
      )
      .map((t) => {
        const out = transactionOut(t, user)
        return base('transaction', t, {
          title: out.merchant_name ?? t.note ?? '',
          subtitle: out.merchant_name_ko,
          amount: t.total,
          occurred_at: t.occurred_at,
          category_ids: [...new Set(t.splits.map((s: Rec) => s.category_id))],
          reviewer_sub: t.reviewer_sub,
        })
      }),
  ].sort((a, b) => b.created_at.localeCompare(a.created_at) || b.id.localeCompare(a.id))
}

export const reviewCount = (user: string): number => reviewItems(user).length

const ownerOf = (i: Rec): string => {
  const table = i.kind === 'receipt' ? store.receipts : store.receiptScans
  return i.kind === 'transaction'
    ? store.transactions.get(i.id)!.created_by
    : table.get(i.id)!.owner_sub
}

route('GET', '/api/v1/review', 'listReviewItems', (c) => {
  let rows = reviewItems(c.user)
  // 확인할 사람을 정하지 않은 항목은 올린 사람의 것이다
  if (c.query.get('mine') === 'true')
    rows = rows.filter((i) => (i.reviewer_sub ?? ownerOf(i)) === subOf(c.user))
  const counts = Object.fromEntries(KINDS.map((k) => [k, rows.filter((i) => i.kind === k).length]))
  const kind = c.query.get('kind')
  return page(kind ? rows.filter((i) => i.kind === kind) : rows, c.query, { counts })
})
