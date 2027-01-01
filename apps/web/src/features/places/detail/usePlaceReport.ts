import { useCallback } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ApiError } from '@/api/client'
import { qk } from '@/api/keys'
import { useToast } from '@/components/Toast'
import { errorText } from '@/hooks/useErrorReporter'

/** 저장 실패를 알린다. 버전이 어긋났으면 이 장소를 다시 읽어 열린 양식이 최신 값을 따르게 한다 */
export function usePlaceReport(placeId: string) {
  const { t } = useTranslation()
  const { notify } = useToast()
  const qc = useQueryClient()
  return useCallback(
    (e: unknown) => {
      notify(errorText(t, e), 'error')
      if (e instanceof ApiError && e.code === 'VERSION_CONFLICT')
        void qc.invalidateQueries({ queryKey: qk.place(placeId) })
    },
    [notify, placeId, qc, t],
  )
}
