import { describe, expect, it } from 'vitest'
import { checkDraft, parseDecimal, priceChange, roundDiv, shareOf, unsureFields } from './check'
import {
  addLine,
  changeCurrency,
  changesOf,
  draftOf,
  linesReady,
  needsWarranty,
  oneYearAfter,
  splitLine,
} from './draft'
import { item, receiptOf } from './fixtures'
import { isPdfPage, lineRatio, scrollTopFor } from './original'
import { choiceOf, confirmBody } from './useReceiptEditor'

const check = (r = receiptOf(), d = draftOf(r)) => checkDraft(r, d)

describe('계산 검사', () => {
  it('내세와 외세 가운데 하나가 맞으면 일치이다', () => {
    expect(check()).toMatchObject({ status: 'ok', gap: 0, failed: [] })
    const excluded = receiptOf({ tax_mode: 'excluded', tax_minor: 80, total_minor: 1080 })
    expect(check(excluded)).toMatchObject({ status: 'ok', gap: 0 })
    // 서버가 두 식을 모두 보내면 하나는 항상 다르다. 다른 쪽이 맞으면 불일치가 아니다
    const both = receiptOf({
      checks: [
        { code: 'included', passed: true },
        { code: 'excluded', passed: false },
      ],
    })
    expect(check(both).status).toBe('ok')
  })

  it('차이 금액을 알리고, 금액을 고치면 바로 다시 계산한다', () => {
    const r = receiptOf({ items: [item(1, 600), item(2, 300)] })
    expect(check(r)).toMatchObject({ status: 'off', gap: -100, failed: ['included'] })
    const d = draftOf(r)
    d.lines[1].amount_minor = 400
    expect(checkDraft(r, d).status).toBe('ok')
  })

  it('할인과 전체 할인을 뺀다', () => {
    const r = receiptOf({
      total_minor: 850,
      items: [item(1, 600, { discount_minor: 50 }), item(2, 400)],
      discounts: [{ name: 'クーポン', amount_minor: 100 }],
    })
    expect(check(r)).toMatchObject({ status: 'ok', gap: 0 })
  })

  it('수량과 단가는 1까지 다를 수 있고 무게로 파는 품목은 보지 않는다', () => {
    const line = (quantity: string, unit: number, amount: number) =>
      check(
        receiptOf({
          total_minor: amount,
          items: [item(1, amount, { quantity, unit_price_minor: unit })],
        }),
      )
    expect(line('3', 200, 600).badLines.size).toBe(0)
    expect(line('3', 200, 601).badLines.size).toBe(0)
    expect([...line('3', 200, 610).badLines]).toEqual(['item-1'])
    expect(line('0.35', 1000, 999).badLines.size).toBe(0)
  })

  it('합계를 고치면 결제 금액과도 다시 비교한다. 한국 현금은 10원 미만 차이를 허용한다', () => {
    const r = receiptOf({
      checks: [{ code: 'payments', passed: true, expected_minor: 1000, actual_minor: 1000 }],
    })
    const d = { ...draftOf(r), total_minor: 1200 }
    expect(checkDraft(r, d).failed).toContain('payments')
    const won = receiptOf({
      currency: 'KRW',
      payments: [{ method: 'cash', amount_minor: 1000 }],
      checks: [{ code: 'payments', passed: true, expected_minor: 1000, actual_minor: 1000 }],
    })
    expect(checkDraft(won, { ...draftOf(won), total_minor: 1009 }).failed).not.toContain('payments')
    expect(checkDraft(won, { ...draftOf(won), total_minor: 1010 }).failed).toContain('payments')
  })

  it('세금 포함 품목이 섞이면 세율별 합계만 본다', () => {
    const r = receiptOf({
      tax_mode: 'mixed',
      total_minor: 1030,
      checks: [{ code: 'rate_total', passed: true, expected_minor: 1030, actual_minor: 1030 }],
    })
    expect(check(r).status).toBe('ok')
  })

  it('합계가 없거나 비교할 값이 없는 영수증', () => {
    expect(check(receiptOf({ total_minor: null }))).toMatchObject({ status: 'off', gap: null })
    expect(check(receiptOf({ items: [], checks: [] })).status).toBe('unknown')
  })

  it('읽기 어려운 칸의 이름을 화면의 칸으로 바꾼다', () => {
    const u = unsureFields(['total', 'issued_date', 'items[3].amount', 'merchant'])
    expect([...u.fields].sort()).toEqual(['date', 'merchant', 'total'])
    expect([...u.lines]).toEqual([3])
  })
})

describe('정수 계산', () => {
  it('십진수를 분수로 읽고 한 번만 반올림한다', () => {
    expect(parseDecimal('0.35')).toEqual({ n: 35n, d: 100n })
    expect(parseDecimal('1/2')).toBeNull()
    expect([roundDiv(5n, 2n), roundDiv(-5n, 2n), roundDiv(7n, 3n)]).toEqual([3, -3, 2])
  })

  it('우리 부담은 고른 품목의 비율이고 모두 고르면 합계 그대로이다', () => {
    const lines = draftOf(receiptOf()).lines
    expect(shareOf(1000, lines)).toBeNull()
    lines[1].ours = false
    expect(shareOf(1000, lines)).toBe(600)
    // 외세 1080의 60%
    expect(shareOf(1080, lines)).toBe(648)
    // 큰 금액도 정확하다
    const big = lines.map((l, i) => ({ ...l, amount_minor: i === 0 ? 1 : 2 }))
    expect(shareOf(9_007_199_254_740_991, big)).toBe(3_002_399_751_580_330)
  })

  it('지난번 가격은 한 개의 값으로 비교한다', () => {
    const [l] = draftOf(receiptOf({ items: [item(1, 480, { quantity: '2' })] })).lines
    expect(priceChange(l, { minor: 228, currency: 'JPY' }, 'JPY')).toBe(12)
    expect(priceChange(l, { minor: 228, currency: 'KRW' }, 'JPY')).toBeNull()
    expect(priceChange({ ...l, quantity: '0.4' }, { minor: 1, currency: 'JPY' }, 'JPY')).toBeNull()
  })
})

describe('고치는 값', () => {
  it('바뀐 칸만 보낸다', () => {
    const r = receiptOf()
    expect(changesOf(r, draftOf(r))).toBeNull()
    expect(changesOf(r, { ...draftOf(r), merchant_name: '北町マート' })).toEqual({
      merchant_name: '北町マート',
    })
    // 날짜를 옮겨도 인쇄된 시각(18:20 JST)은 남는다
    expect(changesOf(r, { ...draftOf(r), issued_on: '2026-12-28' })).toEqual({
      issued_on: '2026-12-28',
      issued_at: '2026-12-28T09:20:00.000Z',
      issued_tz: 'Asia/Tokyo',
    })
  })

  it('품목을 나누면 금액의 합이 그대로이고 새 줄에는 ID가 없다', () => {
    const d = draftOf(receiptOf({ items: [item(1, 601, { discount_minor: 11 })] }))
    const lines = splitLine(d.lines, 'item-1')
    expect(lines.map((l) => [l.id, l.amount_minor, l.discount_minor, l.line])).toEqual([
      ['item-1', 301, 6, 1],
      [undefined, 300, 5, 1],
    ])
    const items = changesOf(receiptOf(), { ...d, lines })?.items
    expect(items).toHaveLength(2)
    expect(items?.[1]).not.toHaveProperty('id')
  })

  it('이름이나 금액이 비면 품목을 저장할 수 없다', () => {
    const { lines } = draftOf(receiptOf())
    expect(linesReady(lines)).toBe(true)
    expect(linesReady(addLine(lines, '', 100))).toBe(false)
    expect(linesReady(addLine(lines, '추가', null))).toBe(false)
  })

  it('통화를 바꾸면 인쇄된 숫자를 지킨다', () => {
    const d = changeCurrency(draftOf(receiptOf()), 'USD')
    expect([d.total_minor, d.lines[0].amount_minor]).toEqual([100_000, 60_000])
    expect(changeCurrency(d, 'JPY').total_minor).toBe(1000)
  })

  it('1만 엔 이상 생활용품만 보증 기간을 묻는다', () => {
    const of = (amount: number, currency = 'JPY', category = 'cat-living') =>
      needsWarranty(
        draftOf(receiptOf({ currency, items: [item(1, amount, { category_id: category })] })),
        'cat-living',
      )
    expect([of(10_000), of(9_999), of(10_000, 'KRW'), of(10_000, 'JPY', 'cat-grocery')]).toEqual([
      true,
      false,
      false,
      false,
    ])
    expect(oneYearAfter('2026-12-29')).toBe('2027-12-29')
    expect(oneYearAfter('2028-02-29')).toBe('2029-02-28')
  })
})

describe('확정 요청', () => {
  it('연결된 영수증은 그 거래를 적는다. 적지 않으면 새 거래로 나뉜다', () => {
    const r = receiptOf({ transaction_id: 't1' })
    expect(confirmBody(r, choiceOf(r), true)).toEqual({
      version: 3,
      scope: 'shared',
      split_by_item: true,
      transaction_id: 't1',
    })
  })

  it('합계만 저장하면 품목으로 나누지 않고 대표 분류를 쓴다', () => {
    const r = receiptOf()
    expect(confirmBody(r, { ...choiceOf(r), our_share_minor: 600 }, false)).toEqual({
      version: 3,
      scope: 'shared',
      split_by_item: false,
      category_id: 'cat-grocery',
      trip_id: null,
      account_id: 'acc-1',
      our_share_minor: 600,
    })
  })

  it('나만 보는 영수증의 분담은 항상 「나」이다', () => {
    const r = receiptOf({ visibility: 'private' })
    expect(confirmBody(r, choiceOf(r), true).scope).toBe('personal')
  })
})

describe('원본의 위치', () => {
  it('줄 번호를 전체 품목 수로 나눈 비율이다', () => {
    expect([lineRatio(1, 4), lineRatio(3, 4), lineRatio(4, 4)]).toEqual([0.25, 0.75, 1])
    expect([lineRatio(9, 4), lineRatio(1, 0)]).toEqual([1, 0])
  })

  it('그 줄을 가운데에 두되 처음과 끝을 넘지 않는다', () => {
    expect(scrollTopFor(0.5, 2000, 600)).toBe(700)
    expect(scrollTopFor(0.1, 2000, 600)).toBe(0)
    expect(scrollTopFor(1, 2000, 600)).toBe(1400)
    expect(scrollTopFor(0.5, 400, 600)).toBe(0)
  })

  it('형식이 PDF이거나 주소가 .pdf로 끝나면 PDF이다', () => {
    const page = (url: string, mime_type?: string) => isPdfPage({ page: 1, url, mime_type })
    expect(page('https://f/x', 'application/pdf')).toBe(true)
    expect(page('https://f/x.pdf?X-Amz-Signature=1')).toBe(true)
    expect(page('https://f/x.pdf', 'image/jpeg')).toBe(false)
    expect(page('https://f/x.jpg?name=a.pdf')).toBe(false)
  })
})
