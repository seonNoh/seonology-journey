import { useCallback } from 'react'
import { useTranslation } from 'react-i18next'
import { api, ApiError } from '@/api/client'
import { UNDO_MS, useToast } from '@/components/Toast'
import { useErrorReporter } from '@/hooks/useErrorReporter'
import { setHidden } from './deletedIds'
import { markSent } from './pendingExpenses'

export { useDeletedIds } from './deletedIds'

/**
 * 카드, 준비물, 지출, 사진의 되돌리기. 삭제 요청을 5초 늦추고 그동안은 화면에서만 숨긴다.
 * 되돌리면 요청을 보내지 않으므로 ID와 바우처, 사진 연결이 그대로 남는다.
 * 화면을 옮겨도 이어지도록 대기 목록은 화면 밖에 둔다.
 */
export type DeleteKind = 'card' | 'checklist' | 'transaction' | 'media'

const waiting = new Map<string, { kind: DeleteKind; timer: number }>()
function sendNow(kind: DeleteKind, id: string) {
  const keepalive = true
  switch (kind) {
    case 'card':
      return api.DELETE('/api/v1/cards/{cardId}', { params: { path: { cardId: id } }, keepalive })
    case 'checklist':
      return api.DELETE('/api/v1/checklists/{id}', { params: { path: { id } }, keepalive })
    case 'transaction':
      return api.DELETE('/api/v1/ledger/transactions/{id}', {
        params: { path: { id } },
        keepalive,
      })
    case 'media':
      return api.DELETE('/api/v1/media/{mediaId}', { params: { path: { mediaId: id } }, keepalive })
  }
}

/** 기다리는 동안 창을 닫으면 남은 삭제를 바로 보낸다 */
function flush() {
  for (const [id, { kind, timer }] of waiting) {
    window.clearTimeout(timer)
    markSent(id)
    void sendNow(kind, id).catch(() => undefined)
  }
  waiting.clear()
}

interface DeleteRequest {
  kind: DeleteKind
  id: string
  /** 알림에 쓸 문구 */
  message: string
  commit: (id: string) => Promise<unknown>
}

export function useDeferredDelete(): (r: DeleteRequest) => void {
  const { t } = useTranslation()
  const { notify } = useToast()
  const report = useErrorReporter()
  return useCallback(
    ({ kind, id, message, commit }) => {
      if (waiting.has(id)) return
      const run = async () => {
        waiting.delete(id)
        markSent(id)
        try {
          await commit(id)
        } catch (e) {
          // 다른 기기가 먼저 지웠다
          if (e instanceof ApiError && e.status === 404) return
          setHidden(id, false)
          report(e, kind)
        }
      }
      setHidden(id, true)
      notify(message, 'ok', {
        durationMs: UNDO_MS,
        action: {
          label: t('common.undo'),
          onAction: () => {
            const job = waiting.get(id)
            if (!job) return
            window.clearTimeout(job.timer)
            waiting.delete(id)
            setHidden(id, false)
          },
        },
      })
      waiting.set(id, { kind, timer: window.setTimeout(() => void run(), UNDO_MS) })
      window.addEventListener('pagehide', flush)
    },
    [t, notify, report],
  )
}
