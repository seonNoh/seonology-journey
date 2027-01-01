export interface Point {
  lat: number
  lng: number
}

const RAD = Math.PI / 180

/** 두 지점의 거리(m) */
export function distanceM(a: Point, b: Point): number {
  const dLat = (b.lat - a.lat) * RAD
  const dLng = (b.lng - a.lng) * RAD
  const h =
    Math.sin(dLat / 2) ** 2 +
    Math.cos(a.lat * RAD) * Math.cos(b.lat * RAD) * Math.sin(dLng / 2) ** 2
  return 2 * 6_371_000 * Math.asin(Math.min(1, Math.sqrt(h)))
}

/** `50.0506312°, 14.3439906°`. 형식이나 범위가 틀리면 null이다 */
export function parseLatLng(text: unknown): Point | null {
  if (typeof text !== 'string') return null
  const m = /^\s*(-?\d{1,3}(?:\.\d+)?)\s*°?\s*,\s*(-?\d{1,3}(?:\.\d+)?)\s*°?\s*$/.exec(text)
  if (!m) return null
  const [lat, lng] = [Number(m[1]), Number(m[2])]
  return Math.abs(lat) <= 90 && Math.abs(lng) <= 180 ? { lat, lng } : null
}

type Box = readonly [south: number, north: number, west: number, east: number]
const inside = (p: Point, boxes: readonly Box[]) =>
  boxes.some(([s, n, w, e]) => p.lat >= s && p.lat < n && p.lng >= w && p.lng < e)

/**
 * 시간대를 고르기 위한 대략의 범위이며 국경이 아니다. 두 나라의 시차가 같아 경계가 조금 어긋나도 날짜는 바뀌지 않는다.
 * 대한해협은 쓰시마(동경 129.1도부터)와 거제(동경 128.8도까지) 사이에서 나눈다.
 */
const KOREA: readonly Box[] = [
  [33, 34, 124.5, 127.6],
  [34, 34.75, 124.5, 128.95],
  [34.75, 38.65, 124.5, 131.95],
]
const JAPAN: readonly Box[] = [
  [24, 33, 122.9, 154],
  [33, 34, 127.6, 142],
  [34, 34.75, 128.95, 142],
  [34.75, 38.65, 131.95, 143],
  [38.65, 41.2, 138.9, 143],
  [41.2, 45.6, 139.2, 145.9],
]

/** 좌표가 일본이나 한국이면 그 나라의 시간대, 아니면 파일의 시차에 맞는 `Etc/GMT` 값이다 */
export function zoneAt(p: Point, offsetMin: number): { timezone: string; offsetMin: number } {
  if (inside(p, KOREA)) return { timezone: 'Asia/Seoul', offsetMin: 540 }
  if (inside(p, JAPAN)) return { timezone: 'Asia/Tokyo', offsetMin: 540 }
  // `Etc/GMT`는 한 시간 단위이고 부호가 반대이다. 30분 단위의 시차는 가까운 시간으로 맞춘다
  const hours = Math.min(14, Math.max(-12, Math.round(offsetMin / 60)))
  return {
    timezone: hours === 0 ? 'Etc/GMT' : `Etc/GMT${hours > 0 ? '-' : '+'}${Math.abs(hours)}`,
    offsetMin: hours * 60,
  }
}
