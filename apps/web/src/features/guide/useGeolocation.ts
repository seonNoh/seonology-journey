import { useEffect, useState } from 'react'

export interface Position {
  lat: number
  lng: number
  accuracy: number
}

export type GeoError = 'denied' | 'unavailable' | 'unsupported' | null

export function useGeolocation(enabled: boolean): { pos: Position | null; error: GeoError } {
  const [pos, setPos] = useState<Position | null>(null)
  const [error, setError] = useState<GeoError>(null)

  useEffect(() => {
    if (!enabled) return
    if (!('geolocation' in navigator)) {
      setError('unsupported')
      return
    }
    const id = navigator.geolocation.watchPosition(
      (p) => {
        setError(null)
        setPos({ lat: p.coords.latitude, lng: p.coords.longitude, accuracy: p.coords.accuracy })
      },
      (e) => setError(e.code === e.PERMISSION_DENIED ? 'denied' : 'unavailable'),
      { enableHighAccuracy: true, maximumAge: 15_000, timeout: 20_000 },
    )
    return () => navigator.geolocation.clearWatch(id)
  }, [enabled])

  return { pos, error }
}

export function useNow(intervalMs: number): number {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), intervalMs)
    return () => window.clearInterval(id)
  }, [intervalMs])
  return now
}

interface BatteryManager {
  level: number
}

/** Battery Status API가 없는 브라우저에서는 알 수 없으므로 null */
export async function readBatteryPct(): Promise<number | null> {
  const nav = navigator as Navigator & { getBattery?: () => Promise<BatteryManager> }
  try {
    const b = await nav.getBattery?.()
    return b ? Math.round(b.level * 100) : null
  } catch {
    return null
  }
}
