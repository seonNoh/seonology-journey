import { useCallback } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ApiError } from '@/api/client'
import { useToast } from '@/components/Toast'

export type Resource = 'card' | 'trip' | 'day' | 'media' | 'expense' | 'checklist'

/** 오류 응답을 사용자 문구로 바꾼다. 서버 메시지 원문은 쓰지 않는다 */
export function errorText(t: (k: string) => string, err: unknown): string {
  if (err instanceof ApiError) {
    const key = `error.${err.code}`
    const text = t(key)
    return text === key ? err.message : text
  }
  return err instanceof Error ? err.message : t('common.error')
}

/**
 * 쓰기 실패를 알린다. 버전 충돌(409)이면 설계서 7.3 문구로 알리고
 * 모든 조회를 무효화해 최신 값을 다시 불러온다.
 * 돌려주는 값이 `conflict`이면 호출자는 열려 있는 편집 내용을 최신 값으로 바꿔야 한다.
 */
export function useErrorReporter() {
  const { t } = useTranslation()
  const { notify } = useToast()
  const qc = useQueryClient()
  return useCallback(
    (err: unknown, resource: Resource = 'card'): 'conflict' | 'error' => {
      if (err instanceof ApiError && err.code === 'VERSION_CONFLICT') {
        notify(t(`error.conflict.${resource}`), 'error')
        void qc.invalidateQueries()
        return 'conflict'
      }
      notify(errorText(t, err), 'error')
      return 'error'
    },
    [t, notify, qc],
  )
}
