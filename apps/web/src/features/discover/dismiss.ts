import { useCallback, useSyncExternalStore } from 'react'
import { useTranslation } from 'react-i18next'
import { api, ApiError } from '@/api/client'
import { useDismiss } from '@/api/discover'
import { UNDO_MS, useToast } from '@/components/Toast'
import { useErrorReporter } from '@/hooks/useErrorReporter'

/**
 * 추천 제외와 되돌리기. 취소하는 요청이 없으므로 요청을 5초 늦추고 그동안은 화면에서만 숨긴다.
 * 화면을 옮겨도 이어지도록 대기 목록은 화면 밖에 둔다. 열쇠는 추천 번호가 아니라 장소 번호이다.
 */
const waiting = new Map<string, number>()
let hidden: ReadonlySet<string> = new Set()
const listeners = new Set<() => void>()

function setHidden(placeId: string, on: boolean) {
  const next = new Set(hidden)
  if (on) next.add(placeId)
  else next.delete(placeId)
  hidden = next
  listeners.forEach((l) => l())
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

/** 목록은 이 장소를 빼고 그린다. 보낸 뒤에도 남겨야 다시 조회하지 않는 「지금 주변」에 나오지 않는다 */
export function useDismissedIds(): ReadonlySet<string> {
  return useSyncExternalStore(subscribe, () => hidden)
}

/** 기다리는 동안 창을 닫으면 남은 요청을 바로 보낸다 */
function flush() {
  for (const [id, timer] of waiting) {
    window.clearTimeout(timer)
    void api
      .POST('/api/v1/discover/recommendations/{id}/dismiss', {
        params: { path: { id } },
        keepalive: true,
      })
      .catch(() => undefined)
  }
  waiting.clear()
}

export function useDeferredDismiss(): (placeId: string, name: string) => void {
  const { t } = useTranslation()
  const { notify } = useToast()
  const report = useErrorReporter()
  const { mutateAsync } = useDismiss()
  return useCallback(
    (placeId, name) => {
      if (waiting.has(placeId)) return
      const run = async () => {
        waiting.delete(placeId)
        try {
          await mutateAsync(placeId)
        } catch (e) {
          // 그사이 지워진 장소이다
          if (e instanceof ApiError && e.status === 404) return
          setHidden(placeId, false)
          report(e)
        }
      }
      setHidden(placeId, true)
      waiting.set(
        placeId,
        window.setTimeout(() => void run(), UNDO_MS),
      )
      window.addEventListener('pagehide', flush)
      notify(t('discover.dismissed', { name }), 'ok', {
        durationMs: UNDO_MS,
        action: {
          label: t('common.undo'),
          onAction: () => {
            const timer = waiting.get(placeId)
            if (timer === undefined) return
            window.clearTimeout(timer)
            waiting.delete(placeId)
            setHidden(placeId, false)
          },
        },
      })
    },
    [t, notify, report, mutateAsync],
  )
}
