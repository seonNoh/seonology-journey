import { useCallback, useEffect, useSyncExternalStore } from 'react'
import { useTranslation } from 'react-i18next'
import { useSettings } from '@/api/settings'
import { formatAmount } from '@/lib/format'

/** 금액 숨김을 켰을 때 숫자 자리에 쓰는 글자(문서 03 「상태와 문구」) */
export const HIDDEN_AMOUNT = '•••••'
export const HIDE_AMOUNTS_KEY = 'journey:hide-amounts'

const listeners = new Set<() => void>()

function readLocal(): boolean {
  try {
    return localStorage.getItem(HIDE_AMOUNTS_KEY) === '1'
  } catch {
    return false
  }
}

export function setLocalHideAmounts(on: boolean): void {
  if (readLocal() === on) return
  try {
    if (on) localStorage.setItem(HIDE_AMOUNTS_KEY, '1')
    else localStorage.removeItem(HIDE_AMOUNTS_KEY)
  } catch {
    /* 저장소 없이도 동작 */
  }
  listeners.forEach((l) => l())
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

/** 서버 설정을 따르고, 아직 받지 못했거나 받지 못하면 이 브라우저에 남은 값을 쓴다 */
export function useHideAmounts(): boolean {
  const local = useSyncExternalStore(subscribe, readLocal)
  return useSettings().data?.hide_amounts ?? local
}

/** 서버 설정을 이 브라우저에 옮겨 둔다. 다음에 열 때 설정을 받기 전에도 금액이 잠깐 보이지 않는다 */
export function useMirrorHideAmounts(enabled: boolean): void {
  const value = useSettings(enabled).data?.hide_amounts
  useEffect(() => {
    if (value !== undefined) setLocalHideAmounts(value)
  }, [value])
}

/** 화면에 쓰는 금액 문자열. 숨김을 켜면 숫자와 통화 대신 `•••••`를 돌려준다 */
export function useAmountText(): (amount: number, currency: string) => string {
  const { i18n } = useTranslation()
  const hidden = useHideAmounts()
  return useCallback(
    (amount, currency) => (hidden ? HIDDEN_AMOUNT : formatAmount(amount, currency, i18n.language)),
    [hidden, i18n.language],
  )
}
