import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, ApiError, unwrap } from './client'
import { qk } from './keys'
import type { UserSettings, UserSettingsPatch } from './types'

/* ───────── 내 정보 ───────── */

export function useMe(enabled = true) {
  return useQuery({
    queryKey: qk.me,
    enabled,
    queryFn: () => unwrap(api.GET('/api/v1/me')),
    refetchInterval: 30_000,
  })
}

/* ───────── 내 설정 ───────── */

export function useSettings(enabled = true) {
  return useQuery({
    queryKey: qk.settings,
    enabled,
    queryFn: () => unwrap(api.GET('/api/v1/me/settings')),
  })
}

/**
 * 보낸 항목만 바꾼다. `version`은 마지막으로 읽은 값이며, `notify`와 `capture_packages`는 전체를 새 값으로 바꾼다.
 * 다른 기기가 먼저 바꿔 409이면 최신 설정을 다시 읽는다. 다시 저장할지는 호출한 화면이 정한다.
 */
export function useSettingsPatch() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: UserSettingsPatch) => unwrap(api.PATCH('/api/v1/me/settings', { body })),
    onSuccess: (settings: UserSettings) => {
      qc.setQueryData<UserSettings>(qk.settings, (old) =>
        old && old.version > settings.version ? old : settings,
      )
    },
    onError: (err) => {
      if (err instanceof ApiError && err.code === 'VERSION_CONFLICT')
        void qc.invalidateQueries({ queryKey: qk.settings })
    },
  })
}
