import { useRef, useState } from 'react'
import { ApiError } from '@/api/client'
import { useTransaction, useTransactionMutations } from '@/api/ledger'
import type { Transaction, TransactionPatchRequest } from '@/api/types'
import { useErrorReporter } from '@/hooks/useErrorReporter'

export type Patch = Omit<TransactionPatchRequest, 'version'>
/** 한 칸의 값. 상대가 같은 칸을 고쳤는지 비교한다 */
export type Read = (tx: Transaction) => unknown

const same = (a: Transaction, b: Transaction, read: Read) =>
  JSON.stringify(read(a)) === JSON.stringify(read(b))

const isConflict = (e: unknown) => e instanceof ApiError && e.code === 'VERSION_CONFLICT'

/**
 * 연 때의 버전으로 저장한다. 409이면 최신 거래를 읽어, 상대가 다른 칸을 고쳤으면 새 버전으로 한 번 더 보내고
 * 같은 칸을 고쳤으면 저장하지 않고 알린다. 다시 저장하면 그때 본 최신 버전으로 보낸다.
 */
export function useFieldSave(id: string) {
  const query = useTransaction(id)
  const { patch } = useTransactionMutations()
  const report = useErrorReporter()
  const base = useRef<Transaction | null>(null)
  const [conflict, setConflict] = useState(false)

  const start = (tx: Transaction) => {
    base.current = tx
    setConflict(false)
  }

  const save = async (body: Patch, read: Read): Promise<boolean> => {
    const opened = base.current
    if (!opened) return false
    const send = (version: number) => patch.mutateAsync({ id, body: { version, ...body } })
    try {
      await send(opened.version)
      return true
    } catch (e) {
      if (!isConflict(e)) {
        report(e, 'transaction')
        return false
      }
      const latest = (await query.refetch()).data
      if (latest && same(opened, latest, read)) {
        try {
          await send(latest.version)
          return true
        } catch (again) {
          report(again, 'transaction')
          return false
        }
      }
      if (latest) base.current = latest
      setConflict(true)
      report(e, 'transaction')
      return false
    }
  }

  return { query, start, save, conflict, busy: patch.isPending }
}
