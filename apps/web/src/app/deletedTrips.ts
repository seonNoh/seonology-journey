import { useSyncExternalStore } from 'react'
import type { Trip } from '@/api/types'

/**
 * 이 브라우저에서 삭제한 여행. 서버에 휴지통 목록 API가 없어 삭제한 화면이 여기에 적어 두고,
 * 설정의 휴지통이 읽어 `POST /trips/{id}/restore`로 되살린다.
 */
export const DELETED_TRIPS_KEY = 'journey:deleted-trips'
/** 서버가 삭제한 여행을 보관하는 기간 */
export const TRASH_DAYS = 30

export interface DeletedTrip {
  id: string
  title: string
  /** ISO 시각 */
  deletedAt: string
  /** 적어 둔 화면이 넘긴 경우에만 있다 */
  start_date?: string
  end_date?: string
}

const EMPTY: DeletedTrip[] = []
const listeners = new Set<() => void>()
let cache: { raw: string | null; list: DeletedTrip[] } = { raw: null, list: EMPTY }

function isDeletedTrip(v: unknown): v is DeletedTrip {
  const o = v as Record<string, unknown> | null
  return (
    typeof o === 'object' &&
    o !== null &&
    ['id', 'title', 'deletedAt'].every((k) => typeof o[k] === 'string')
  )
}

/** 같은 저장값이면 같은 배열을 돌려준다(useSyncExternalStore의 조건) */
export function readDeletedTrips(): DeletedTrip[] {
  let raw: string | null = null
  try {
    raw = localStorage.getItem(DELETED_TRIPS_KEY)
  } catch {
    /* 저장소 없이도 동작 */
  }
  if (raw === cache.raw) return cache.list
  let list = EMPTY
  try {
    const parsed: unknown = JSON.parse(raw ?? '[]')
    if (Array.isArray(parsed)) list = parsed.filter(isDeletedTrip)
  } catch {
    /* 깨진 값은 빈 목록으로 본다 */
  }
  cache = { raw, list }
  return list
}

function write(list: DeletedTrip[]) {
  try {
    localStorage.setItem(DELETED_TRIPS_KEY, JSON.stringify(list))
  } catch {
    /* 저장하지 못하면 휴지통에 나오지 않는다 */
  }
  listeners.forEach((l) => l())
}

const withinTrash = (trip: DeletedTrip) =>
  Date.now() - Date.parse(trip.deletedAt) < TRASH_DAYS * 86_400_000

/** 여행 삭제가 성공한 뒤 부른다 */
export function rememberDeletedTrip(
  trip: Pick<Trip, 'id' | 'title'> & Partial<Pick<Trip, 'start_date' | 'end_date'>>,
): void {
  const { id, title, start_date, end_date } = trip
  const rest = readDeletedTrips().filter((x) => x.id !== id && withinTrash(x))
  write([{ id, title, start_date, end_date, deletedAt: new Date().toISOString() }, ...rest])
}

/** 여행을 되살렸거나 더 되살릴 수 없을 때 부른다 */
export function forgetDeletedTrip(id: string): void {
  write(readDeletedTrips().filter((x) => x.id !== id))
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  // 다른 탭에서 삭제한 여행도 바로 보인다
  window.addEventListener('storage', listener)
  return () => {
    listeners.delete(listener)
    window.removeEventListener('storage', listener)
  }
}

/** 보관 기간이 남은 여행만 최근에 삭제한 순서로 */
export function useDeletedTrips(): DeletedTrip[] {
  return useSyncExternalStore(subscribe, readDeletedTrips).filter(withinTrash)
}
