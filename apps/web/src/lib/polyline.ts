export type LngLat = [number, number]

/**
 * 인코딩된 폴리라인(정밀도 5)을 [lng, lat] 배열로 푼다.
 * 형식이 맞지 않으면 빈 배열을 돌려준다. API 정의에는 문자열이라고만 적혀 있어 구글 인코딩을 가정한다.
 */
export function decodePolyline(encoded: string | undefined | null, precision = 5): LngLat[] {
  if (!encoded) return []
  const factor = 10 ** precision
  const out: LngLat[] = []
  let index = 0
  let lat = 0
  let lng = 0
  try {
    while (index < encoded.length) {
      for (const axis of [0, 1] as const) {
        let result = 0
        let shift = 0
        let byte: number
        do {
          if (index >= encoded.length) return []
          byte = encoded.charCodeAt(index++) - 63
          if (byte < 0 || byte > 63) return []
          result |= (byte & 0x1f) << shift
          shift += 5
        } while (byte >= 0x20)
        const delta = result & 1 ? ~(result >> 1) : result >> 1
        if (axis === 0) lat += delta
        else lng += delta
      }
      out.push([lng / factor, lat / factor])
    }
  } catch {
    return []
  }
  return out
}

/** 테스트와 목 서버가 쓰는 인코더 */
export function encodePolyline(points: LngLat[], precision = 5): string {
  const factor = 10 ** precision
  let prevLat = 0
  let prevLng = 0
  let out = ''
  const enc = (v: number) => {
    let n = v < 0 ? ~(v << 1) : v << 1
    let s = ''
    while (n >= 0x20) {
      s += String.fromCharCode((0x20 | (n & 0x1f)) + 63)
      n >>= 5
    }
    return s + String.fromCharCode(n + 63)
  }
  for (const [lng, lat] of points) {
    const la = Math.round(lat * factor)
    const lo = Math.round(lng * factor)
    out += enc(la - prevLat) + enc(lo - prevLng)
    prevLat = la
    prevLng = lo
  }
  return out
}
