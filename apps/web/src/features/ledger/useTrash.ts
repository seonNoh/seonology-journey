import { useCallback } from 'react'
import { useTranslation } from 'react-i18next'
import { api, fetchAllPages, PAGE_LIMIT, unwrap } from '@/api/client'
import { useTransactionMutations } from '@/api/ledger'
import type { Transaction } from '@/api/types'
import { useToast } from '@/components/Toast'
import { useErrorReporter } from '@/hooks/useErrorReporter'

/** 휴지통에 있는 거래의 현재 버전. 삭제하면 버전이 오르므로 되살리기 전에 다시 읽는다 */
async function trashed(ids: ReadonlySet<string>, days: readonly string[]) {
  const sorted = [...days].sort()
  const rows = await fetchAllPages<Transaction>(async (cursor) =>
    unwrap(
      api.GET('/api/v1/ledger/transactions', {
        params: {
          query: { deleted: true, from: sorted[0], to: sorted.at(-1), cursor, limit: PAGE_LIMIT },
        },
      }),
    ).then((page) => ({ items: page.items, nextCursor: page.nextCursor ?? null })),
  )
  return rows.filter((tx) => ids.has(tx.id)).map(({ id, version }) => ({ id, version }))
}

/** 거래를 휴지통으로 옮기고 5초 동안 되돌리기를 보인다. 먼저 수정된 거래는 지우지 않고 알린다 */
export function useTrash() {
  const { t } = useTranslation()
  const { notify } = useToast()
  const report = useErrorReporter()
  const { batch } = useTransactionMutations()
  const run = batch.mutateAsync

  const restore = useCallback(
    async (rows: readonly Pick<Transaction, 'id' | 'booked_on'>[]) => {
      try {
        const items = await trashed(
          new Set(rows.map((r) => r.id)),
          rows.map((r) => r.booked_on),
        )
        const result = await run({ action: 'restore', items })
        if (result.succeeded.length < rows.length) notify(t('book.restoreFailed'), 'error')
        else notify(t('book.restored'), 'ok')
      } catch (e) {
        report(e, 'transaction')
      }
    },
    [run, notify, report, t],
  )

  /** 지운 거래의 ID를 돌려준다. 요청이 실패하면 빈 목록이다 */
  const remove = useCallback(
    async (rows: readonly Pick<Transaction, 'id' | 'booked_on' | 'version'>[]) => {
      try {
        const result = await run({
          action: 'delete',
          items: rows.map(({ id, version }) => ({ id, version })),
        })
        const gone = rows.filter((r) => result.succeeded.includes(r.id))
        if (result.conflicts.length > 0)
          notify(t('book.batch.conflicts', { n: result.conflicts.length }), 'error')
        if (gone.length > 0)
          notify(t('book.deleted', { n: gone.length }), 'ok', {
            action: { label: t('common.undo'), onAction: () => void restore(gone) },
          })
        return gone.map((r) => r.id)
      } catch (e) {
        report(e, 'transaction')
        return []
      }
    },
    [run, notify, report, restore, t],
  )

  return { remove, restore, busy: batch.isPending }
}
