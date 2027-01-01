import { buildTransaction, newBudget, newMerchant, newRule } from './ledger'
import { buildReceipt, newScan, printedGrocery, printedReceipt, seedConfirmed } from './receipts'
import { addDays, jstIso, store, type ReceiptFile, type Rec } from './store'
import { sha256Hex } from './png'
import { nowIso, subOf, uuidv7 } from './util'

/** 가계부와 영수증의 예시 자료. 가게 이름, 금액, 계정은 모두 지어낸 값이다 */

type Flow = 'expense' | 'income' | 'non_consumption'
type Category = [number, number, string, string, string, Flow, 'fixed' | 'variable', string]

/** `migrations/0012_seed_categories.sql`과 같은 번호, 코드, 이름, 순서 */
const CATEGORIES: Category[] = [
  [1, 0, 'food', '식비', '食費', 'expense', 'variable', 'utensils'],
  [2, 1, 'food.grocery', '장보기', '食料品', 'expense', 'variable', 'shopping-basket'],
  [3, 1, 'food.eatout', '외식·카페', '外食・カフェ', 'expense', 'variable', 'utensils'],
  [4, 1, 'food.alcohol', '술', '酒類', 'expense', 'variable', 'wine'],
  [5, 0, 'home', '집', '住まい', 'expense', 'fixed', 'house'],
  [6, 5, 'home.rent', '집세·관리비', '家賃・管理費', 'expense', 'fixed', 'house'],
  [7, 5, 'home.repair', '집수리', '住まいの修繕', 'expense', 'variable', 'wrench'],
  [8, 5, 'utility', '전기·가스·수도', '光熱・水道', 'expense', 'fixed', 'lightbulb'],
  [9, 0, 'living', '생활용품·가구', '家具・家事用品', 'expense', 'variable', 'sofa'],
  [10, 0, 'clothing', '옷·신발', '衣服・靴', 'expense', 'variable', 'shirt'],
  [11, 0, 'health', '병원·약', '医療・薬', 'expense', 'variable', 'heart-pulse'],
  [12, 0, 'transport', '교통', '交通', 'expense', 'variable', 'train-front'],
  [13, 12, 'transport.daily', '대중교통', '電車・バス', 'expense', 'variable', 'train-front'],
  [14, 12, 'transport.car', '자동차', '自動車', 'expense', 'variable', 'car'],
  [15, 0, 'telecom', '휴대폰·인터넷', '通信', 'expense', 'fixed', 'smartphone'],
  [16, 0, 'education', '배움·책', '教育・学び', 'expense', 'variable', 'graduation-cap'],
  [17, 0, 'leisure', '취미·문화', '趣味・娯楽', 'expense', 'variable', 'clapperboard'],
  [18, 17, 'subscription', '구독', 'サブスク', 'expense', 'fixed', 'repeat'],
  [19, 0, 'travel', '여행', '旅行', 'expense', 'variable', 'plane'],
  [20, 19, 'travel.transport', '여행 교통·항공', '旅行の交通', 'expense', 'variable', 'plane'],
  [21, 19, 'travel.lodging', '숙박', '宿泊', 'expense', 'variable', 'bed-double'],
  [22, 19, 'travel.activity', '관광·입장권', '観光・入場料', 'expense', 'variable', 'ticket'],
  [23, 19, 'travel.package', '패키지 여행', 'パック旅行', 'expense', 'variable', 'luggage'],
  [24, 19, 'souvenir', '여행 선물', 'お土産', 'expense', 'variable', 'gift'],
  [25, 0, 'beauty', '미용', '理美容', 'expense', 'variable', 'scissors'],
  [26, 0, 'social', '경조사·선물', '交際費', 'expense', 'variable', 'users'],
  [27, 0, 'allowance', '용돈', 'こづかい', 'expense', 'fixed', 'wallet'],
  [28, 0, 'insurance', '보험료', '保険料', 'expense', 'fixed', 'shield'],
  [29, 0, 'fee', '수수료·환산 차이', '手数料', 'expense', 'variable', 'percent'],
  [30, 0, 'misc', '기타', 'その他', 'expense', 'variable', 'circle-ellipsis'],
  [40, 0, 'nc.tax', '세금', '税金', 'non_consumption', 'fixed', 'landmark'],
  [41, 0, 'nc.social', '연금·건강보험', '社会保険料', 'non_consumption', 'fixed', 'hand-coins'],
  [42, 0, 'nc.loan', '대출 이자', 'ローン利息', 'non_consumption', 'fixed', 'banknote'],
  [50, 0, 'in.salary', '월급', '給与', 'income', 'fixed', 'briefcase-business'],
  [51, 0, 'in.bonus', '상여', '賞与', 'income', 'variable', 'sparkles'],
  [52, 0, 'in.side', '부수입', '副収入', 'income', 'variable', 'coins'],
  [53, 0, 'in.interest', '이자·배당', '利息・配当', 'income', 'variable', 'trending-up'],
  [54, 0, 'in.other', '기타 수입', 'その他の収入', 'income', 'variable', 'banknote'],
]

const categoryId = (n: number) => `0198c000-0000-7000-8000-${String(n).padStart(12, '0')}`
const cat = (code: string) => categoryId(CATEGORIES.find((c) => c[2] === code)![0])

export const newAccount = (over: Rec): Rec => ({
  id: uuidv7(),
  currency: 'JPY',
  owner_sub: null,
  visibility: 'shared',
  in_net_worth: true,
  issuer: null,
  mask: null,
  closing_day: null,
  payment_day: null,
  payment_month_offset: 1,
  settle_account_id: null,
  fx_fee_bps: 0,
  point_rate: null,
  sort_order: 1000,
  closed_at: null,
  version: 1,
  ...over,
})

const [SEON, KKOGU] = [subOf('seon'), subOf('kkogu')]

function clear(): void {
  for (const m of [
    store.accounts,
    store.categories,
    store.merchants,
    store.rules,
    store.transactions,
    store.budgets,
    store.settlements,
    store.fxRates,
    store.receiptScans,
    store.receiptFiles,
    store.receipts,
  ])
    m.clear()
}

/** 평일마다 조금씩 다른 환율. 1엔의 가격이다 */
function seedRates(today: string): void {
  let i = 0
  for (let d = '2025-09-25'; d <= today; d = addDays(d, 1), i++) {
    if ([0, 6].includes(new Date(d).getUTCDay())) continue
    const step = String((i * 7) % 13).padStart(2, '0')
    store.fxRates.set(d, {
      KRW: `9.2${step}`,
      USD: `0.0064${step}`,
      EUR: `0.0055${step}`,
      GBP: `0.0048${step}`,
      AUD: `0.0097${step}`,
      HKD: `0.0502${step}`,
      SGD: `0.0083${step}`,
      THB: `0.2101${step}`,
    })
  }
}

function add(user: string, body: Rec): Rec {
  const at = `${body.on}`
  const t = buildTransaction(
    {
      id: uuidv7(),
      type: 'expense',
      occurred_at: body.now ? nowIso() : jstIso(at, body.time ?? '12:00'),
      occurred_tz: 'Asia/Tokyo',
      total: { minor: body.minor, currency: body.currency ?? 'JPY' },
      trip_id: null,
      ...body,
    },
    user,
  )
  if (body.review_state) t.review_state = body.review_state
  if (body.deleted) t.deleted_at = nowIso()
  store.transactions.set(t.id, t)
  return t
}

function scanned(user: string, over: Rec, lines: number, scan: Rec = {}): Rec {
  const s: Rec = {
    ...newScan({ id: uuidv7(), source: 'camera', ...over }, user),
    state: 'done',
    doc_type: 'receipt',
    ...scan,
  }
  const file: ReceiptFile = {
    page: 1,
    mime_type: 'image/png',
    byte_size: 48000,
    sha256_hex: sha256Hex(Buffer.from(s.id)),
    width_px: 600,
    height_px: 1200,
    lines,
  }
  store.receiptScans.set(s.id, s)
  store.receiptFiles.set(s.id, [file])
  return s
}

export function seedLedger(ctx: { ongoing: string; past: string; today: string }): void {
  const { today } = ctx
  const ago = (n: number) => addDays(today, -n)
  clear()
  seedRates(today)
  store.household = {
    base_currency: 'JPY',
    month_start_day: 1,
    share_mode: 'equal',
    share_bps: { [SEON]: 5000, [KKOGU]: 5000 },
    income_gross: false,
    home: null,
    version: 1,
  }
  for (const [n, parent, code, name_ko, name_ja, flow, cost_type, icon] of CATEGORIES)
    store.categories.set(categoryId(n), {
      id: categoryId(n),
      parent_id: parent ? categoryId(parent) : null,
      code,
      name_ko,
      name_ja,
      flow,
      cost_type,
      icon,
      sort_order: n * 10,
      archived_at: null,
      version: 1,
    })

  // ───────── 계정 ─────────
  const account = (name: string, kind: string, over: Rec = {}): string => {
    const a = newAccount({ name, kind, sort_order: (store.accounts.size + 1) * 10, ...over })
    store.accounts.set(a.id, a)
    return a.id
  }
  const bank = account('공동 생활비 통장', 'bank')
  const joint = account('생활비 카드', 'credit_card', {
    mask: '4321',
    closing_day: 15,
    payment_day: 10,
    settle_account_id: bank,
  })
  const cash = account('공동 지갑', 'cash')
  const seonCard = account('여행 겸용 카드', 'credit_card', {
    owner_sub: SEON,
    mask: '1188',
    fx_fee_bps: 363,
    closing_day: 31,
    payment_day: 27,
  })
  const kkoguCard = account('장보기 카드', 'credit_card', {
    owner_sub: KKOGU,
    mask: '7702',
    closing_day: 10,
    payment_day: 5,
  })
  const ic = account('교통카드', 'transit_card', { owner_sub: SEON })
  account('쇼핑 포인트', 'points', { owner_sub: KKOGU, point_rate: '1' })
  const won = account('원화 통장', 'bank', { owner_sub: SEON, currency: 'KRW' })
  const salary = account('월급 통장', 'bank', {
    owner_sub: SEON,
    visibility: 'balance_only',
    mask: '3015',
  })
  const pocketA = account('개인 저금통', 'cash', { owner_sub: SEON, visibility: 'private' })
  const pocketB = account('용돈 통장', 'bank', { owner_sub: KKOGU, visibility: 'private' })
  account('해지한 카드', 'credit_card', { closed_at: ago(60) })
  // 서버가 옛 지출을 옮길 때 만드는 계정
  const legacy = (name: string, kind: string, currency: string) =>
    account(name, kind, { currency, issuer: 'journey-v3', in_net_worth: false, sort_order: 9000 })
  const oldCard = legacy('옛 카드 (JPY)', 'credit_card', 'JPY')
  const oldCash = legacy('옛 현금 (JPY)', 'cash', 'JPY')
  const oldWon = legacy('옛 카드 (KRW)', 'credit_card', 'KRW')

  const open = (
    user: string,
    account_id: string,
    minor: number,
    currency = 'JPY',
    over: Rec = {},
  ) =>
    add(user, {
      type: 'opening',
      on: ago(125),
      minor,
      currency,
      entries: [{ account_id, amount_minor: minor }],
      ...over,
    })
  open('seon', bank, 850_000)
  open('seon', cash, 30_000)
  open('seon', ic, 4_000)
  open('seon', won, 1_200_000, 'KRW')
  open('seon', salary, 620_000)
  open('seon', pocketA, 55_000, 'JPY', { visibility: 'private' })
  open('kkogu', pocketB, 80_000, 'JPY', { visibility: 'private' })

  // ───────── 가게와 규칙 ─────────
  const shops: [string, string | null, string, Rec?][] = [
    [
      '中央スーパー',
      '중앙 슈퍼',
      'food.grocery',
      { reg_no: 'T1234567890123', aliases: ['チュウオウスーパー'] },
    ],
    ['青葉マーケット', '아오바 마켓', 'food.grocery'],
    ['食堂みなと', '식당 미나토', 'food.eatout'],
    ['喫茶ひだまり', '찻집 히다마리', 'food.eatout'],
    ['くらし薬局', '생활 약국', 'health'],
    ['北町衣料', '기타마치 의류', 'clothing'],
    ['東都電力', '도토 전력', 'utility'],
    ['ひかり通信', '히카리 통신', 'telecom'],
    ['みどり不動産', '미도리 부동산', 'home.rent'],
    ['シネマ配信', '영화 구독', 'subscription'],
    ['이치란 라멘', null, 'food.eatout'],
    ['스이카 충전', null, 'travel.transport'],
    ['면세점', null, 'souvenir'],
    ['바다식당', '바다식당', 'food.eatout'],
    ['Harbor Books', null, 'education'],
  ]
  for (const [name, name_ko, code, over] of shops) {
    const m = newMerchant(name, { name_ko, default_category_id: cat(code), ...over })
    store.merchants.set(m.id, m)
  }
  for (const r of [
    newRule({ id: uuidv7(), value: '中央スーパー', category_id: cat('food.grocery'), hits: 14 }),
    newRule({
      id: uuidv7(),
      field: 'item',
      operator: 'contains',
      value: 'ビール',
      category_id: cat('food.alcohol'),
      hits: 6,
    }),
    newRule({
      id: uuidv7(),
      value: '喫茶ひだまり',
      category_id: cat('food.eatout'),
      source: 'learned',
      hits: 3,
    }),
  ])
    store.rules.set(r.id, r)

  // ───────── 지난 네 달의 생활비 ─────────
  // 진행 중인 여행이 어제 시작하므로 그저께까지 넣는다
  for (let k = 110; k >= 2; k--) {
    const on = ago(k)
    const dom = Number(on.slice(8))
    if (k % 3 === 0)
      add('kkogu', {
        on,
        time: '18:40',
        minor: 2380 + ((k * 37) % 29) * 110,
        merchant_name: k % 2 ? '中央スーパー' : '青葉マーケット',
        account_id: kkoguCard,
      })
    if (k % 5 === 0)
      add('seon', {
        on,
        time: '19:20',
        minor: 1640 + ((k * 13) % 17) * 120,
        merchant_name: k % 2 ? '食堂みなと' : '喫茶ひだまり',
        account_id: seonCard,
      })
    if (k % 4 === 0)
      add('seon', {
        on,
        time: '08:30',
        minor: 360 + (k % 3) * 80,
        account_id: ic,
        category_id: cat('transport.daily'),
      })
    if (k % 9 === 0)
      add('kkogu', {
        on,
        time: '15:10',
        minor: 1280 + (k % 7) * 210,
        account_id: joint,
        category_id: cat('living'),
      })
    if (dom === 1)
      add('seon', { on, minor: 118_000, merchant_name: 'みどり不動産', account_id: bank })
    if (dom === 5) add('seon', { on, minor: 6_980, merchant_name: 'ひかり通信', account_id: joint })
    if (dom === 10)
      add('kkogu', { on, minor: 1_490, merchant_name: 'シネマ配信', account_id: joint })
    if (dom === 12) add('seon', { on, minor: 9_830, merchant_name: '東都電力', account_id: bank })
    if (dom === 25) {
      add('seon', {
        type: 'income',
        on,
        minor: 312_000,
        account_id: salary,
        category_id: cat('in.salary'),
        scope: 'shared',
      })
      add('kkogu', {
        type: 'income',
        on,
        minor: 268_000,
        account_id: bank,
        category_id: cat('in.salary'),
      })
      add('seon', {
        type: 'transfer',
        on,
        minor: 200_000,
        scope: 'shared',
        entries: [
          { account_id: salary, amount_minor: -200_000 },
          { account_id: bank, amount_minor: 200_000 },
        ],
      })
    }
  }

  // ───────── 종류별 예시 ─────────
  add('kkogu', {
    on: ago(4),
    time: '17:05',
    minor: 5480,
    merchant_name: 'くらし薬局',
    account_id: joint,
    splits: [
      { category_id: cat('living'), amount_minor: 3200 },
      { category_id: cat('health'), amount_minor: 1480 },
      { category_id: cat('food.grocery'), amount_minor: 800 },
    ],
  })
  const coat = add('kkogu', {
    on: ago(20),
    minor: 8900,
    merchant_name: '北町衣料',
    account_id: joint,
  })
  add('kkogu', {
    type: 'refund',
    on: ago(14),
    minor: 8900,
    merchant_name: '北町衣料',
    account_id: joint,
    refund_of: coat.id,
  })
  add('seon', {
    on: ago(9),
    time: '22:10',
    minor: 1250,
    currency: 'USD',
    merchant_name: 'Harbor Books',
    account_id: seonCard,
    review_state: 'needs_review',
  })
  add('seon', {
    type: 'transfer',
    on: ago(8),
    minor: 48_000,
    note: '카드 대금',
    entries: [
      { account_id: bank, amount_minor: -48_000 },
      { account_id: joint, amount_minor: 48_000 },
    ],
  })
  add('seon', {
    type: 'transfer',
    on: ago(7),
    minor: 3_000,
    note: '교통카드 충전',
    entries: [
      { account_id: cash, amount_minor: -3_000 },
      { account_id: ic, amount_minor: 3_000 },
    ],
  })
  add('seon', {
    on: ago(6),
    minor: 3_000,
    account_id: seonCard,
    category_id: cat('social'),
    note: '대신 낸 선물',
    beneficiary_sub: KKOGU,
  })
  add('kkogu', {
    on: ago(40),
    minor: 148_000,
    account_id: joint,
    category_id: cat('living'),
    note: '냉장고',
    one_off: true,
    warranty_until: addDays(today, 325),
  })
  // 영수증보다 먼저 들어온 결제. 가게 이름이 없어 확인함에서 연결 후보로 보인다
  add('kkogu', {
    on: ago(2),
    time: '09:00',
    minor: 2400,
    account_id: kkoguCard,
    category_id: cat('misc'),
    status: 'pending',
    review_state: 'needs_review',
  })
  add('seon', {
    on: ago(3),
    minor: 1200,
    account_id: joint,
    category_id: cat('misc'),
    note: '중복 입력',
    deleted: true,
  })
  add('seon', { on: today, now: true, minor: 8420, merchant_name: '東都電力', account_id: bank })

  // 상대에게 보이지 않는 개인 거래
  const own = { visibility: 'private' }
  add('seon', {
    ...own,
    on: today,
    now: true,
    minor: 1980,
    merchant_name: '골목 책방',
    account_id: pocketA,
    category_id: cat('education'),
  })
  add('seon', {
    ...own,
    on: ago(16),
    minor: 6600,
    note: '깜짝 선물',
    account_id: pocketA,
    category_id: cat('social'),
  })
  add('kkogu', {
    ...own,
    on: ago(2),
    minor: 3300,
    merchant_name: '작은 화장품점',
    account_id: pocketB,
    category_id: cat('beauty'),
  })
  add('kkogu', {
    ...own,
    on: today,
    now: true,
    minor: 5000,
    note: '몰래 산 선물',
    account_id: pocketB,
    category_id: cat('souvenir'),
    trip_id: ctx.ongoing,
  })

  // ───────── 여행 지출 ─────────
  // 기존 지출 화면의 합계가 4,490엔과 54,000원이다. 진행 중인 여행에 공동 거래를 더 넣지 않는다
  const trip = { on: today, now: true, trip_id: ctx.ongoing }
  add('seon', {
    ...trip,
    minor: 1490,
    merchant_name: '이치란 라멘',
    account_id: oldCard,
    category_id: cat('food.eatout'),
  })
  add('seon', {
    ...trip,
    minor: 3000,
    merchant_name: '스이카 충전',
    account_id: oldCash,
    category_id: cat('travel.transport'),
  })
  add('seon', {
    ...trip,
    minor: 54_000,
    currency: 'KRW',
    merchant_name: '면세점',
    account_id: oldWon,
    category_id: cat('souvenir'),
    review_state: 'needs_review',
  })
  const jeju = (off: number, minor: number, code: string, merchant_name?: string) =>
    add('seon', {
      on: addDays('2025-10-10', off),
      minor,
      currency: 'KRW',
      account_id: won,
      category_id: cat(code),
      trip_id: ctx.past,
      merchant_name,
    })
  for (let i = 0; i < 4; i++) {
    jeju(i, 42_000 + i * 3_000, 'food.eatout', '바다식당')
    jeju(i, 18_000 + i * 1_000, 'travel.transport')
    if (i < 3) jeju(i, 150_000, 'travel.lodging')
    if (i > 0) jeju(i, 24_000, 'travel.activity')
  }

  // ───────── 예산과 정산 ─────────
  const month = (n: number) => {
    const d = new Date(`${today.slice(0, 7)}-01T00:00:00Z`)
    d.setUTCMonth(d.getUTCMonth() - n)
    return d.toISOString().slice(0, 10)
  }
  const budget = (over: Rec, minor: number) => {
    const b = newBudget({ ...over, amount: { minor, currency: 'JPY' } })
    store.budgets.set(b.id, b)
  }
  for (const m of [month(1), month(0)]) {
    budget({ month: m }, 320_000)
    budget({ month: m, category_id: cat('food.grocery'), rollover: 'surplus' }, 45_000)
    budget({ month: m, category_id: cat('food.eatout') }, 30_000)
    budget({ month: m, category_id: cat('living') }, 20_000)
    budget({ month: m, category_id: cat('beauty'), owner_sub: KKOGU }, 12_000)
  }
  budget({ kind: 'trip', trip_id: ctx.ongoing }, 300_000)
  budget({ kind: 'trip', trip_id: ctx.ongoing, category_id: cat('food.eatout') }, 60_000)
  const settled: Rec = {
    id: uuidv7(),
    from: month(3),
    to: addDays(month(2), -1),
    from_sub: SEON,
    to_sub: KKOGU,
    amount_minor_jpy: 12_400,
    transaction_id: null,
    created_at: jstIso(month(2), '21:00'),
  }
  store.settlements.set(settled.id, settled)

  // ───────── 영수증 ─────────
  const receipt = (
    user: string,
    printed: ReturnType<typeof printedGrocery>,
    at: string,
    scan: Rec = {},
    over: Rec = {},
  ) => {
    const s = scanned(
      user,
      { captured_at: at, captured_tz: 'Asia/Tokyo', ...scan },
      printed.lines.length,
    )
    const r = buildReceipt(s, 1, printed, at, over)
    store.receipts.set(r.id, r)
    return r
  }
  const jst = (n: number, time: string) => jstIso(ago(n), time)
  // 가격 이력: 같은 우유를 다른 날, 다른 가격에 샀다
  seedConfirmed(receipt('kkogu', printedGrocery(218), jst(74, '18:10')), 'kkogu')
  seedConfirmed(receipt('kkogu', printedGrocery(228), jst(39, '18:12')), 'kkogu')
  const first = receipt('seon', printedReceipt('dining'), jst(11, '19:42'))
  seedConfirmed(first, 'seon', 'auto_confirmed')
  // 합계만 저장하고 품목은 확인할 영수증
  const partial = receipt('kkogu', printedReceipt('mismatch'), jst(17, '17:20'))
  seedConfirmed(partial, 'kkogu', 'total_only', { split_by_item: false })
  receipt('kkogu', printedGrocery(238), jst(2, '18:24'))
  receipt('seon', printedReceipt('usd'), jst(5, '11:02'))
  receipt(
    'seon',
    printedReceipt('dining'),
    jst(11, '19:42'),
    {},
    { review_state: 'duplicate', duplicate_of: first.id },
  )
  // 개인 영수증. 상대의 목록, 확인함, 가격 이력에 나오지 않는다
  const hidden = printedGrocery(99)
  seedConfirmed(receipt('kkogu', hidden, jst(30, '12:30'), own), 'kkogu', 'confirmed', {
    account_id: pocketB,
  })
  receipt('kkogu', printedReceipt('refund'), jst(3, '13:15'), own)
  receipt('seon', printedReceipt('krw'), jst(13, '13:00'), own)

  scanned('seon', { captured_at: jst(1, '20:15'), captured_tz: 'Asia/Tokyo' }, 6, {
    state: 'failed',
    doc_type: null,
    failure_code: 'MODEL_UNAVAILABLE',
  })
  scanned('kkogu', own, 5, { state: 'failed', doc_type: null, failure_code: 'IMAGE_UNREADABLE' })
}
