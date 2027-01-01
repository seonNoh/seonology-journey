import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { useTransactionMutations } from '@/api/ledger'
import { useReceiptMutations } from '@/api/receipts'
import type { LedgerScope, Receipt, ReceiptConfirmRequest, Transaction } from '@/api/types'
import { useToast } from '@/components/Toast'
import { useErrorReporter } from '@/hooks/useErrorReporter'
import { changesOf, draftOf, linesReady, type ReceiptDraft } from './draft'

export interface ConfirmChoice {
  scope: LedgerScope
  account_id: string | null
  /** 품목에 분류가 없거나 합계만 저장할 때 쓴다 */
  category_id: string | null
  trip_id: string | null
  /** 붙일 거래. 없으면 새 거래를 만든다 */
  match_id: string | null
  /** 우리 부담. null이면 합계 전부 */
  our_share_minor: number | null
}

export const choiceOf = (r: Receipt): ConfirmChoice => ({
  scope: r.suggested.scope,
  account_id: r.suggested.account_id ?? null,
  category_id: r.suggested.category_id ?? null,
  trip_id: r.suggested.trip_id ?? null,
  match_id: r.suggested.matches[0]?.transaction_id ?? null,
  our_share_minor: null,
})

/** 확정 요청. 이미 연결된 영수증은 그 거래를 적어야 새 거래로 나뉘지 않는다(D6) */
export function confirmBody(
  r: Receipt,
  choice: ConfirmChoice,
  byItem: boolean,
): ReceiptConfirmRequest {
  const target = r.transaction_id ?? choice.match_id
  const split = byItem && r.items.length > 0
  const useCategory = !split || r.items.some((i) => !i.category_id)
  return {
    version: r.version,
    scope: r.visibility === 'private' ? 'personal' : choice.scope,
    split_by_item: split,
    ...(useCategory && choice.category_id ? { category_id: choice.category_id } : {}),
    ...(target
      ? { transaction_id: target }
      : {
          trip_id: choice.trip_id,
          ...(choice.account_id ? { account_id: choice.account_id } : {}),
          ...(choice.our_share_minor !== null ? { our_share_minor: choice.our_share_minor } : {}),
        }),
  }
}

/**
 * 고치는 값과 저장. 고친 칸을 먼저 저장하고 그 버전으로 확정한다.
 * 다른 기기에서 먼저 고쳤으면(409) 최신 값으로 바꾼다.
 */
export function useReceiptEditor(receipt: Receipt, onDone?: () => void) {
  const { t } = useTranslation()
  const nav = useNavigate()
  const { notify } = useToast()
  const report = useErrorReporter()
  const { patch, confirm, reject } = useReceiptMutations()
  const { patch: patchTransaction } = useTransactionMutations()
  const [base, setBase] = useState(receipt)
  const [draft, setDraft] = useState<ReceiptDraft>(() => draftOf(receipt))
  const [conflict, setConflict] = useState(false)
  const [busy, setBusy] = useState(false)

  const changes = changesOf(base, draft)
  if (receipt.version > base.version && !busy && (conflict || !changes)) {
    // 나눠 낸 품목은 서버에 없는 값이므로 같은 줄이면 남긴다
    const ours = new Map(draft.lines.map((l) => [l.id, l.ours]))
    const next = draftOf(receipt)
    setBase(receipt)
    setDraft({
      ...next,
      lines: next.lines.map((l) => ({ ...l, ours: ours.get(l.id) ?? true })),
    })
    setConflict(false)
  }

  const run = async (work: () => Promise<void>) => {
    if (busy) return
    setBusy(true)
    try {
      await work()
    } catch (e) {
      if (report(e, 'receipt') === 'conflict') setConflict(true)
    } finally {
      setBusy(false)
    }
  }

  /** 고친 칸을 저장한다. 합계만 저장할 때 품목이 덜 채워져 있으면 품목은 보내지 않는다 */
  const persist = async (byItem: boolean): Promise<Receipt> => {
    const body = changesOf(base, draft, byItem || linesReady(draft.lines))
    if (!body) return base
    const saved = await patch.mutateAsync({
      id: base.id,
      body: { version: base.version, ...body },
    })
    setBase(saved)
    const ours = draft.lines.map((l) => l.ours)
    const next = draftOf(saved)
    setDraft({ ...next, lines: next.lines.map((l, i) => ({ ...l, ours: ours[i] ?? true })) })
    return saved
  }

  const openTransaction = (tx: Transaction) => ({
    action: { label: t('receipt.openTransaction'), onAction: () => void nav(`/ledger/${tx.id}`) },
  })

  return {
    base,
    draft,
    setDraft,
    busy,
    dirty: changes !== null,
    /** 확인하고 거래로 저장한다. `byItem`이 false이면 합계만 저장한다 */
    save: (choice: ConfirmChoice, byItem: boolean, warranty: string | null) =>
      run(async () => {
        const saved = await persist(byItem)
        const result = await confirm.mutateAsync({
          id: saved.id,
          body: confirmBody(saved, choice, byItem),
        })
        setBase(result.receipt)
        const tx = result.transaction
        if (warranty)
          await patchTransaction
            .mutateAsync({ id: tx.id, body: { version: tx.version, warranty_until: warranty } })
            .catch((e: unknown) => report(e, 'transaction'))
        // 이미 연결된 거래의 금액은 영수증을 고쳐도 서버가 바꾸지 않을 수 있다
        const kept =
          !!saved.transaction_id &&
          !!draft.total_minor &&
          changes?.total_minor !== undefined &&
          tx.total.minor !== saved.total_minor
        notify(
          t(kept ? 'receipt.savedAmountKept' : byItem ? 'receipt.saved' : 'receipt.savedTotal'),
          'ok',
          openTransaction(tx),
        )
        onDone?.()
      }),
    /** 연결된 거래에서 떼어 새 거래로 저장한다. `transaction_id` 없이 확정하는 것이 분리 요청이다 */
    detach: (choice: ConfirmChoice) =>
      run(async () => {
        const saved = await persist(true)
        const body = confirmBody(
          { ...saved, transaction_id: null },
          { ...choice, match_id: null },
          true,
        )
        const result = await confirm.mutateAsync({ id: saved.id, body })
        setBase(result.receipt)
        const same = result.transaction.id === saved.transaction_id
        notify(
          t(same ? 'receipt.detach.nothing' : 'receipt.detach.done'),
          same ? 'info' : 'ok',
          openTransaction(result.transaction),
        )
      }),
    exclude: () =>
      run(async () => {
        const saved = await reject.mutateAsync({ id: base.id, version: base.version })
        setBase(saved)
        notify(t('receipt.excluded'), 'ok')
        onDone?.()
      }),
  }
}
