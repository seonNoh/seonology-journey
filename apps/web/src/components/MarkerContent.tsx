import { markerText, type MapMarker } from './mapTypes'

/** 마커 안의 내용. Google 지도와 시험용 지도가 함께 쓴다 */
export function MarkerContent({ marker }: { marker: MapMarker }) {
  const text = markerText(marker)
  if (!marker.imageUrl) return <>{text}</>
  return (
    <>
      <img
        src={marker.imageUrl}
        alt=""
        draggable={false}
        style={{ width: '100%', height: '100%', objectFit: 'cover', borderRadius: 'inherit' }}
      />
      {text ? (
        <span className="absolute -right-2 -top-2 flex h-6 min-w-6 items-center justify-center rounded-pill bg-brand px-1.5 text-caption tabular-nums text-brand-on">
          {text}
        </span>
      ) : null}
    </>
  )
}
