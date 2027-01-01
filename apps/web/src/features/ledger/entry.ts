import type {
  CategoryRule,
  LedgerAccount,
  LedgerCategory,
  Merchant,
  Money,
  Transaction,
  TransactionCreateRequest,
  TransactionType,
  Trip,
} from '@/api/types'
import { isSpending } from './model'

/** 지출 입력의 기본값과 저장할 계정 금액 */

type LedgerEntryInput = NonNullable<TransactionCreateRequest['entries']>[number]
export type LedgerSplitInput = NonNullable<TransactionCreateRequest['splits']>[number]

export const ENTRY_TYPES = ['expense', 'income', 'transfer', 'refund'] as const
export type EntryType = (typeof ENTRY_TYPES)[number]

/** 유럽중앙은행이 고시하지 않아 서버가 환산하지 못하는 통화 */
const NOT_QUOTED: readonly string[] = ['TWD', 'VND']
export const needsYen = (currency: string) => NOT_QUOTED.includes(currency)

/** 계정에서 나간 돈은 음수이다 */
const SIGN: Partial<Record<TransactionType, 1 | -1>> = { expense: -1, income: 1, refund: 1 }

/**
 * 한 계정으로 낸 거래의 계정 금액. 보통은 계정만 보내고 서버가 환산한다.
 * 환율이 없는 통화는 엔 금액과 원래 금액을 함께 보낸다.
 */
export function paidFrom(
  type: TransactionType,
  total: Money,
  accountId: string,
  yen: number | null,
): { account_id: string } | { entries: LedgerEntryInput[] } {
  const sign = SIGN[type]
  if (yen === null || !sign) return { account_id: accountId }
  return {
    entries: [
      {
        account_id: accountId,
        amount_minor: sign * yen,
        original: { minor: sign * total.minor, currency: total.currency },
      },
    ],
  }
}

/** 이체의 계정 금액. 통화가 다르면 받은 금액을 따로 받는다 */
export const moved = (
  from: string,
  sent: number,
  to: string,
  received: number,
): LedgerEntryInput[] => [
  { account_id: from, amount_minor: -sent },
  { account_id: to, amount_minor: received },
]

/* ───────── 기본값 ───────── */

const ZONE_CURRENCY: Record<string, string> = {
  'Asia/Tokyo': 'JPY',
  'Asia/Seoul': 'KRW',
  'Asia/Taipei': 'TWD',
  'Asia/Bangkok': 'THB',
  'Asia/Ho_Chi_Minh': 'VND',
  'Asia/Saigon': 'VND',
  'Asia/Hong_Kong': 'HKD',
  'Asia/Singapore': 'SGD',
  'Europe/London': 'GBP',
  'Europe/Paris': 'EUR',
  'Europe/Berlin': 'EUR',
  'Europe/Madrid': 'EUR',
  'Europe/Rome': 'EUR',
  'Europe/Amsterdam': 'EUR',
  'Europe/Vienna': 'EUR',
  'America/New_York': 'USD',
  'America/Los_Angeles': 'USD',
  'America/Chicago': 'USD',
  'Pacific/Honolulu': 'USD',
  'Pacific/Guam': 'USD',
  'Australia/Sydney': 'AUD',
  'Australia/Melbourne': 'AUD',
}

export const tripOn = (date: string, trips: readonly Trip[]): Trip | undefined =>
  trips.find((t) => t.start_date <= date && date <= t.end_date)

/** 여행지의 통화. 시간대로 알 수 없으면 그 여행에서 마지막에 쓴 통화이다 */
export function tripCurrency(trip: Trip, recent: readonly Transaction[]): string | undefined {
  return ZONE_CURRENCY[trip.timezone] ?? recent.find((tx) => tx.trip_id === trip.id)?.total.currency
}

const norm = (text: string) => text.normalize('NFKC').toLowerCase().replace(/\s/g, '')

function matches(rule: CategoryRule, name: string): boolean {
  const [value, text] = [norm(rule.value), norm(name)]
  if (rule.operator === 'equals') return text === value
  return rule.operator === 'prefix' ? text.startsWith(value) : text.includes(value)
}

/** 사람이 만든 규칙, 배운 규칙, 가게의 기본 분류, 같은 가게, 최근에 쓴 분류 순서로 찾는다 */
export function guessCategory({
  type,
  name,
  merchant,
  rules,
  recent,
  categories,
}: {
  type: EntryType
  name: string
  merchant?: Merchant
  rules: readonly CategoryRule[]
  recent: readonly Transaction[]
  categories: readonly LedgerCategory[]
}): string | undefined {
  const income = type === 'income'
  const usable = (id: string | null | undefined): id is string =>
    categories.some((c) => c.id === id && !c.archived_at && (c.flow === 'income') === income)
  const same = recent.filter((tx) => (income ? tx.type === 'income' : isSpending(tx)))
  const single = (tx: Transaction) => (tx.splits.length === 1 ? tx.splits[0].category_id : null)
  const rule = name
    ? rules
        .filter((r) => r.enabled && r.field === 'merchant' && matches(r, name))
        .sort(
          (a, b) =>
            Number(a.source !== 'user') - Number(b.source !== 'user') || a.priority - b.priority,
        )[0]
    : undefined
  return [
    income ? undefined : rule?.category_id,
    income ? undefined : merchant?.default_category_id,
    ...(name ? same.filter((tx) => norm(tx.merchant_name ?? '') === norm(name)).map(single) : []),
    ...same.map(single),
  ].find(usable)
}

/** 같은 가게, 같은 통화에서 마지막에 쓴 계정. 없으면 그 통화의 첫 계정이다 */
export function guessAccount({
  name,
  currency,
  recent,
  accounts,
}: {
  name: string
  currency: string
  recent: readonly Transaction[]
  /** 고를 수 있는 계정만 넘긴다 */
  accounts: readonly LedgerAccount[]
}): string | undefined {
  const usable = (id: string | undefined) => accounts.some((a) => a.id === id)
  const paid = recent.filter((tx) => tx.type !== 'transfer' && tx.entries.length === 1)
  const last = (list: readonly Transaction[]) =>
    list.map((tx) => tx.entries[0].account_id).find(usable)
  return (
    (name ? last(paid.filter((tx) => norm(tx.merchant_name ?? '') === norm(name))) : undefined) ??
    last(paid.filter((tx) => tx.total.currency === currency)) ??
    accounts.find((a) => a.currency === currency)?.id ??
    accounts[0]?.id
  )
}

/** 자주 간 가게. 많이 간 순서이고 같으면 최근 순서이다 */
export function frequentMerchants(recent: readonly Transaction[], limit = 5) {
  const seen = new Map<string, { id: string; name: string; name_ko: string | null; n: number }>()
  for (const tx of recent) {
    if (!tx.merchant_id || !tx.merchant_name || !isSpending(tx)) continue
    const old = seen.get(tx.merchant_id)
    if (old) old.n += 1
    else
      seen.set(tx.merchant_id, {
        id: tx.merchant_id,
        name: tx.merchant_name,
        name_ko: tx.merchant_name_ko ?? null,
        n: 1,
      })
  }
  return [...seen.values()].sort((a, b) => b.n - a.n).slice(0, limit)
}
