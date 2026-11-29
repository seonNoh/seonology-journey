import type { CardCategory } from '@/api/types'

const KEY = 'journey:alarm-defaults'

/**
 * 카테고리별 기본 알람(분). 서버에는 기본값을 저장할 필드가 없어(API 정의에 없음) 이 브라우저에만 보관하고
 * 새 카드를 만들 때 알람 칸의 초기값으로 쓴다.
 */
export function loadAlarmDefaults(): Partial<Record<CardCategory, number[]>> {
  try {
    const raw = localStorage.getItem(KEY)
    return raw ? (JSON.parse(raw) as Partial<Record<CardCategory, number[]>>) : {}
  } catch {
    return {}
  }
}

export function saveAlarmDefaults(v: Partial<Record<CardCategory, number[]>>) {
  try {
    localStorage.setItem(KEY, JSON.stringify(v))
  } catch {
    /* 저장하지 못해도 화면은 동작한다 */
  }
}
