import { useState } from 'react'
import type { PinMapProps } from './pinTypes'

/** 시험용 핀 지도(`VITE_MAP_PROVIDER=mock`). 누른 곳이 가운데가 된다. 가로와 세로는 0.02도이다 */
export default function MockPinMap({ start, target, onMove, ariaLabel }: PinMapProps) {
  const [moved, setMoved] = useState(start)
  const [seen, setSeen] = useState(target)
  if (target !== seen) {
    setSeen(target)
    if (target) setMoved(target)
  }
  return (
    <button
      type="button"
      aria-label={ariaLabel}
      data-testid="pin-map"
      data-lat={moved.lat}
      data-lng={moved.lng}
      className="h-full w-full bg-bg-weak"
      onClick={(e) => {
        const box = e.currentTarget.getBoundingClientRect()
        const ratio = (at: number, size: number) => (size ? at / size - 0.5 : 0.25)
        const at = {
          lat: moved.lat - ratio(e.clientY - box.top, box.height) * 0.02,
          lng: moved.lng + ratio(e.clientX - box.left, box.width) * 0.02,
        }
        setMoved(at)
        onMove(at)
      }}
    />
  )
}
