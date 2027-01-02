import {
  keepPreviousData,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
  type QueryClient,
  type QueryKey,
} from '@tanstack/react-query'
import { api, fetchAllPages, PAGE_LIMIT, unwrap } from './client'
import { qk, qkAll } from './keys'
import type {
  AccountCreateRequest,
  AccountPatchRequest,
  BalanceRequest,
  Budget,
  BudgetReplaceRequest,
  CategoryRule,
  CategoryRuleCreateRequest,
  CategoryRulePatchRequest,
  HouseholdSettings,
  HouseholdSettingsPatch,
  LedgerAccount,
  LedgerCategory,
  LedgerCategoryCreateRequest,
  LedgerCategoryPatchRequest,
  Merchant,
  MerchantPatchRequest,
  ReviewState,
  Settlement,
  SettlementCreateRequest,
  Transaction,
  TransactionBatchRequest,
  TransactionCreateRequest,
  TransactionPatchRequest,
  TransactionType,
} from './types'

/**
 * 가계부의 조회와 저장. 첫 화면에 들어가지 않도록 `hooks.ts`에서 다시 내보내지 않는다.
 * 화면은 `@/api/ledger`에서 직접 가져온다.
 */

const refresh = (qc: QueryClient, keys: readonly QueryKey[]) =>
  Promise.all(keys.map((queryKey) => qc.invalidateQueries({ queryKey })))

/**
 * 거래가 바뀌면 요약, 예산, 정산, 계정 잔액, 여행 지출, 확인함, 사진에 붙은 지출이 함께 바뀐다.
 * 지운 거래의 상세를 다시 읽으면 404이므로 `removed`는 표시만 해 두고 다음에 열 때 읽는다.
 */
export function refreshTransactions(qc: QueryClient, removed: readonly string[] = []) {
  for (const id of removed)
    void qc.invalidateQueries({ queryKey: qk.transaction(id), refetchType: 'none' })
  return Promise.all([
    qc.invalidateQueries({
      queryKey: qk.ledger,
      predicate: ({ queryKey }) =>
        !(queryKey[1] === 'transaction' && removed.includes(String(queryKey[2]))),
    }),
    refresh(qc, [qkAll.review, qkAll.expenses, qkAll.mediaDetails]),
  ])
}

/* ───────── 거래 ───────── */

export interface TransactionFilters {
  /** 현지 날짜 `YYYY-MM-DD` */
  from?: string
  to?: string
  type?: TransactionType
  category?: string
  account?: string
  trip?: string
  place?: string
  payer?: string
  review?: ReviewState
  q?: string
  min_minor_jpy?: number
  /** 휴지통의 거래 */
  deleted?: boolean
}

/** 합계(`totals`)와 상대의 개인 거래 수(`hidden_count`)는 모든 쪽에 같은 값으로 온다 */
export function useTransactions(filters: TransactionFilters = {}, limit = 50, enabled = true) {
  return useInfiniteQuery({
    queryKey: qk.transactionList(filters, limit),
    enabled,
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      unwrap(
        api.GET('/api/v1/ledger/transactions', {
          params: { query: { ...filters, cursor: pageParam, limit } },
        }),
      ),
    getNextPageParam: (last) => last.nextCursor ?? undefined,
    // 조건을 바꾸는 동안 이전 목록을 남긴다
    placeholderData: keepPreviousData,
  })
}

export function useTransaction(id: string | undefined) {
  return useQuery({
    queryKey: qk.transaction(id ?? ''),
    enabled: !!id,
    queryFn: () =>
      unwrap(api.GET('/api/v1/ledger/transactions/{id}', { params: { path: { id: id! } } })),
  })
}

export function useTransactionMutations() {
  const qc = useQueryClient()
  const saved = (tx: Transaction) => {
    qc.setQueryData<Transaction>(qk.transaction(tx.id), (old) =>
      old && old.version > tx.version ? old : tx,
    )
    // 새 가게 이름은 가게를, `learn`은 규칙을 만든다
    return Promise.all([refreshTransactions(qc), refresh(qc, [qkAll.merchants, qk.categoryRules])])
  }
  return {
    create: useMutation({
      mutationFn: (body: TransactionCreateRequest) =>
        unwrap(api.POST('/api/v1/ledger/transactions', { body })),
      onSuccess: saved,
    }),
    patch: useMutation({
      mutationFn: ({ id, body }: { id: string; body: TransactionPatchRequest }) =>
        unwrap(api.PATCH('/api/v1/ledger/transactions/{id}', { params: { path: { id } }, body })),
      onSuccess: saved,
    }),
    /** 휴지통으로 옮긴다. 되돌리기는 `batch`의 `restore`이다 */
    remove: useMutation({
      mutationFn: (id: string) =>
        unwrap(api.DELETE('/api/v1/ledger/transactions/{id}', { params: { path: { id } } })),
      onSuccess: (_d, id) => refreshTransactions(qc, [id]),
    }),
    /** 버전이 다른 거래는 오류가 아니라 결과의 `conflicts`로 온다 */
    batch: useMutation({
      mutationFn: (body: TransactionBatchRequest) =>
        unwrap(api.POST('/api/v1/ledger/transactions:batch', { body })),
      onSuccess: (result, body) =>
        refreshTransactions(qc, body.action === 'delete' ? result.succeeded : []),
    }),
  }
}

/* ───────── 요약 ───────── */

/** `month`는 `YYYY-MM` */
export function useLedgerSummary(month: string) {
  return useQuery({
    queryKey: qk.ledgerSummary(month),
    queryFn: () => unwrap(api.GET('/api/v1/ledger/summary', { params: { query: { month } } })),
    placeholderData: keepPreviousData,
  })
}

export function useTripLedger(tripId: string | undefined) {
  return useQuery({
    queryKey: qk.tripLedger(tripId ?? ''),
    enabled: !!tripId,
    queryFn: () =>
      unwrap(api.GET('/api/v1/trips/{tripId}/ledger', { params: { path: { tripId: tripId! } } })),
  })
}

/** 지난 여행으로 만든 예산 초안. 초안을 보일 때만 `enabled`를 켠다 */
export function useBudgetDraft(tripId: string | undefined, enabled = true) {
  return useQuery({
    queryKey: qk.budgetDraft(tripId ?? ''),
    enabled: enabled && !!tripId,
    queryFn: () =>
      unwrap(
        api.GET('/api/v1/trips/{tripId}/budget-draft', { params: { path: { tripId: tripId! } } }),
      ),
  })
}

/* ───────── 예산 ───────── */

/** 한 달 또는 한 여행. `month`는 달의 첫날 `YYYY-MM-01`이며 저장 요청의 `month`와 같다 */
export type BudgetScope = { month: string } | { trip_id: string }

export function useBudgets(scope: BudgetScope, enabled = true) {
  return useQuery({
    queryKey: qk.budgets(scope),
    enabled,
    queryFn: () =>
      fetchAllPages<Budget>((cursor) =>
        unwrap(
          api.GET('/api/v1/ledger/budgets', {
            params: { query: { ...scope, cursor, limit: PAGE_LIMIT } },
          }),
        ),
      ),
  })
}

/** 그 달이나 여행의 예산 전체를 보낸 값으로 바꾼다 */
export function useBudgetReplace() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: BudgetReplaceRequest) => unwrap(api.PUT('/api/v1/ledger/budgets', { body })),
    onSuccess: () => refresh(qc, [qkAll.budgets, qkAll.ledgerSummary, qkAll.tripLedger]),
  })
}

/* ───────── 정산 ───────── */

export function useSettlementPreview(from: string, to: string, enabled = true) {
  return useQuery({
    queryKey: qk.settlement(from, to),
    enabled,
    queryFn: () =>
      unwrap(api.GET('/api/v1/ledger/settlement', { params: { query: { from, to } } })),
  })
}

export function useSettlements() {
  return useQuery({
    queryKey: qk.settlements,
    queryFn: () =>
      fetchAllPages<Settlement>((cursor) =>
        unwrap(
          api.GET('/api/v1/ledger/settlements', {
            params: { query: { cursor, limit: PAGE_LIMIT } },
          }),
        ),
      ),
  })
}

export function useSettlementCreate() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: SettlementCreateRequest) =>
      unwrap(api.POST('/api/v1/ledger/settlements', { body })),
    // 계정을 고르면 이체 거래도 생긴다
    onSuccess: () => refreshTransactions(qc),
  })
}

/* ───────── 계정 ───────── */

export function useAccounts(includeClosed = false) {
  return useQuery({
    queryKey: qk.accounts(includeClosed),
    queryFn: () =>
      fetchAllPages<LedgerAccount>((cursor) =>
        unwrap(
          api.GET('/api/v1/ledger/accounts', {
            params: { query: { include_closed: includeClosed, cursor, limit: PAGE_LIMIT } },
          }),
        ),
      ),
  })
}

export function useAccountMutations() {
  const qc = useQueryClient()
  // 시작 잔액과 잔액 맞추기는 거래로 기록된다
  const onSuccess = () => refreshTransactions(qc)
  return {
    create: useMutation({
      mutationFn: (body: AccountCreateRequest) =>
        unwrap(api.POST('/api/v1/ledger/accounts', { body })),
      onSuccess,
    }),
    patch: useMutation({
      mutationFn: ({ id, body }: { id: string; body: AccountPatchRequest }) =>
        unwrap(api.PATCH('/api/v1/ledger/accounts/{id}', { params: { path: { id } }, body })),
      onSuccess,
    }),
    /** 실제 잔액에 맞춘다. 차이는 서버가 조정 거래로 남긴다 */
    adjustBalance: useMutation({
      mutationFn: ({ id, body }: { id: string; body: BalanceRequest }) =>
        unwrap(
          api.POST('/api/v1/ledger/accounts/{id}/balance', { params: { path: { id } }, body }),
        ),
      onSuccess,
    }),
  }
}

/* ───────── 분류, 가게, 규칙 ───────── */

export function useLedgerCategories() {
  return useQuery({
    queryKey: qk.ledgerCategories,
    queryFn: () =>
      fetchAllPages<LedgerCategory>((cursor) =>
        unwrap(
          api.GET('/api/v1/ledger/categories', {
            params: { query: { cursor, limit: PAGE_LIMIT } },
          }),
        ),
      ),
  })
}

export function useLedgerCategoryMutations() {
  const qc = useQueryClient()
  const onSuccess = () => refresh(qc, [qk.ledgerCategories])
  return {
    create: useMutation({
      mutationFn: (body: LedgerCategoryCreateRequest) =>
        unwrap(api.POST('/api/v1/ledger/categories', { body })),
      onSuccess,
    }),
    patch: useMutation({
      mutationFn: ({ id, body }: { id: string; body: LedgerCategoryPatchRequest }) =>
        unwrap(api.PATCH('/api/v1/ledger/categories/{id}', { params: { path: { id } }, body })),
      onSuccess,
    }),
  }
}

/** 가게 검색의 첫 쪽. 입력 후보에 쓴다 */
export function useMerchants(q: string, enabled = true, limit = 20) {
  const query = q.trim()
  return useQuery({
    queryKey: qk.merchants(query),
    enabled,
    queryFn: async () => {
      const page = await unwrap(
        api.GET('/api/v1/ledger/merchants', {
          params: { query: { q: query || undefined, limit } },
        }),
      )
      return page.items
    },
    placeholderData: keepPreviousData,
  })
}

/** `merge_into`를 보내면 다른 가게에 합친다 */
export function useMerchantPatch() {
  const qc = useQueryClient()
  return useMutation<Merchant, Error, { id: string; body: MerchantPatchRequest }>({
    mutationFn: ({ id, body }) =>
      unwrap(api.PATCH('/api/v1/ledger/merchants/{id}', { params: { path: { id } }, body })),
    onSuccess: () =>
      refresh(qc, [qkAll.merchants, qk.transactions, qk.receipts, qkAll.priceHistory]),
  })
}

export function useCategoryRules() {
  return useQuery({
    queryKey: qk.categoryRules,
    queryFn: () =>
      fetchAllPages<CategoryRule>((cursor) =>
        unwrap(
          api.GET('/api/v1/ledger/rules', { params: { query: { cursor, limit: PAGE_LIMIT } } }),
        ),
      ),
  })
}

export function useCategoryRuleMutations() {
  const qc = useQueryClient()
  const onSuccess = () => refresh(qc, [qk.categoryRules])
  return {
    create: useMutation({
      mutationFn: (body: CategoryRuleCreateRequest) =>
        unwrap(api.POST('/api/v1/ledger/rules', { body })),
      onSuccess: (_d, body) =>
        // 지난 거래에도 적용하면 분류별 금액이 바뀐다
        body.apply_to_past ? Promise.all([onSuccess(), refreshTransactions(qc)]) : onSuccess(),
    }),
    patch: useMutation({
      mutationFn: ({ id, body }: { id: string; body: CategoryRulePatchRequest }) =>
        unwrap(api.PATCH('/api/v1/ledger/rules/{id}', { params: { path: { id } }, body })),
      onSuccess,
    }),
    remove: useMutation({
      mutationFn: (id: string) =>
        unwrap(api.DELETE('/api/v1/ledger/rules/{id}', { params: { path: { id } } })),
      onSuccess,
    }),
  }
}

/* ───────── 가구 설정, 환율 ───────── */

export function useHouseholdSettings() {
  return useQuery({
    queryKey: qk.household,
    queryFn: () => unwrap(api.GET('/api/v1/household/settings')),
  })
}

export function useHouseholdSettingsPatch() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: HouseholdSettingsPatch) =>
      unwrap(api.PATCH('/api/v1/household/settings', { body })),
    onSuccess: (settings: HouseholdSettings) => {
      qc.setQueryData(qk.household, settings)
      return refresh(qc, [qkAll.ledgerSummary, qkAll.settlement])
    },
  })
}

/** 날짜별 기준 환율. 값은 소수 문자열이며 화면에 그대로 표시한다. 환산은 서버가 한다 */
export function useFxRates(date: string, base: string, quotes: readonly string[], enabled = true) {
  const list = [...quotes].sort().join(',')
  return useQuery({
    queryKey: qk.fx(date, base, list),
    enabled: enabled && !!date && !!list,
    queryFn: () =>
      unwrap(api.GET('/api/v1/ledger/fx', { params: { query: { date, base, quotes: list } } })),
    staleTime: 60 * 60_000,
  })
}
