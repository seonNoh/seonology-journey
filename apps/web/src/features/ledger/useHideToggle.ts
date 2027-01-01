import { useSettings, useSettingsPatch } from '@/api/settings'
import { setLocalHideAmounts, useHideAmounts } from '@/app/amounts'
import { useErrorReporter } from '@/hooks/useErrorReporter'

/** 금액 숨김을 바꾼다. 설정 화면의 「금액 숨김」과 같은 값이다 */
export function useHideToggle() {
  const report = useErrorReporter()
  const settings = useSettings()
  const patch = useSettingsPatch()
  const saved = useHideAmounts()
  const hidden = patch.isPending ? !!patch.variables.hide_amounts : saved
  return {
    hidden,
    disabled: patch.isPending || settings.isLoading,
    toggle: () => {
      // 설정을 받지 못하면 이 브라우저에만 적용한다
      if (!settings.data) return setLocalHideAmounts(!hidden)
      patch.mutate(
        { version: settings.data.version, hide_amounts: !hidden },
        { onError: (e) => report(e, 'settings') },
      )
    },
  }
}
