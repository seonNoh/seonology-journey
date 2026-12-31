import { useSyncExternalStore } from 'react'

/**
 * 삭제를 기다리거나 이미 삭제한 자료의 ID. 화면을 옮겨도 이어지도록 화면 밖에 둔다.
 * 오늘 화면이 첫 화면에 들어가므로 삭제 요청을 다루는 deferredDelete.ts와 나눈다.
 */
let hidden: ReadonlySet<string> = new Set()
const listeners = new Set<() => void>()

export function setHidden(id: string, on: boolean) {
  const next = new Set(hidden)
  if (on) next.add(id)
  else next.delete(id)
  hidden = next
  listeners.forEach((l) => l())
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

/** 목록은 이 ID의 항목을 빼고 그린다 */
export function useDeletedIds(): ReadonlySet<string> {
  return useSyncExternalStore(subscribe, () => hidden)
}
