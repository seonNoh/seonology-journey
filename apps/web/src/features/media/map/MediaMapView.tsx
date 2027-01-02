import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useMediaMap } from '@/api/media'
import type { MediaCluster } from '@/api/types'
import { LazyMap, type MapMarker, type MapTarget, type MapView } from '@/components/LazyMap'
import { ErrorNotice } from '@/components/ui'
import { errorText } from '@/hooks/useErrorReporter'
import { COLOR_PRIMARY } from '@/lib/cardMeta'

export interface MediaMapViewProps {
  tripId?: string
  /** 촬영지 날짜 `YYYY-MM-DD`. 양 끝을 포함한다 */
  from?: string
  to?: string
  /** 사진 한 장을 눌렀을 때. 묶음을 누르면 부르지 않고 지도를 확대한다 */
  onOpen: (mediaId: string) => void
  className?: string
}

/**
 * 지도를 사진에 맞추기 전의 첫 조회. 배율 13의 칸은 약 1km이다.
 * 배율이 낮으면 한 지역의 사진이 묶음 하나로 합쳐지고, 지도가 사진이 없는 그 중심만 비춘다
 */
export const WORLD: MapView = { west: -180, south: -85, east: 180, north: 85, zoom: 13 }
/** 묶음을 누를 때마다 확대할 단계 */
const ZOOM_STEP = 2
/** 이 배율에서도 묶여 있으면 같은 자리에서 찍은 사진이다 */
const MAX_ZOOM = 21
/** 범위의 끝에 걸친 사진이 반올림으로 빠지지 않게 넓히는 폭. 약 10m */
const PAD = 0.0001

const NO_CLUSTERS: MediaCluster[] = []

/** 동서남북 끝의 묶음. 첫 조회는 잘게 나뉘어 수가 많으므로 지도를 맞추는 데 필요한 것만 그린다 */
export function edgesOf(clusters: MediaCluster[]): MediaCluster[] {
  if (clusters.length <= 4) return clusters
  const end = (of: (c: MediaCluster) => number) =>
    clusters.reduce((a, c) => (of(c) > of(a) ? c : a))
  return [
    ...new Set([
      end((c) => c.geom.lng),
      end((c) => -c.geom.lng),
      end((c) => c.geom.lat),
      end((c) => -c.geom.lat),
    ]),
  ]
}

export const padView = (v: MapView): MapView => ({
  west: Math.max(-180, v.west - PAD),
  south: Math.max(-85, v.south - PAD),
  east: Math.min(180, v.east + PAD),
  north: Math.min(85, v.north + PAD),
  zoom: v.zoom,
})

/** 사진을 지도에 묶어 보인다. 조건이 바뀌면 새 사진에 맞춰 지도를 다시 그린다 */
export function MediaMapView(props: MediaMapViewProps) {
  return <ClusterMap key={`${props.tripId}|${props.from}|${props.to}`} {...props} />
}

function ClusterMap({ tripId, from, to, onOpen, className = '' }: MediaMapViewProps) {
  const { t } = useTranslation()
  const [view, setView] = useState<MapView | null>(null)
  const [target, setTarget] = useState<MapTarget>()
  const query = useMediaMap({ ...(view ?? WORLD), tripId, from, to })
  const found = query.data ?? NO_CLUSTERS
  // 지도의 범위를 처음 읽는 동안에는 첫 조회의 결과가 남아 있다
  const [first, setFirst] = useState<MediaCluster[]>()
  const clusters = useMemo(
    () => (!view || found === first ? edgesOf(found) : found),
    [view, found, first],
  )

  const markers = useMemo<MapMarker[]>(
    () =>
      clusters.map((c) => ({
        id: c.media_id,
        lat: c.geom.lat,
        lng: c.geom.lng,
        color: COLOR_PRIMARY,
        imageUrl: c.thumb_url,
        count: c.count > 1 ? c.count : undefined,
        label: c.count > 1 ? t('albums.map.cluster', { n: c.count }) : t('albums.map.one'),
      })),
    [clusters, t],
  )

  const onMarkerClick = (id: string) => {
    const c = clusters.find((x) => x.media_id === id)
    if (!c) return
    const zoom = view?.zoom ?? WORLD.zoom
    if (c.count === 1 || zoom >= MAX_ZOOM) return onOpen(c.media_id)
    setTarget({ ...c.geom, zoom: Math.min(MAX_ZOOM, zoom + ZOOM_STEP) })
  }

  return (
    <div className={`relative ${className}`} data-testid="media-map">
      <LazyMap
        markers={markers}
        keepView
        target={target}
        onViewChange={(v) => {
          if (!view) setFirst(found)
          setView(padView(v))
        }}
        onMarkerClick={onMarkerClick}
        className="h-full w-full"
        ariaLabel={t('map.label')}
        fallbackText={t('map.unavailable')}
      />
      {query.isError ? (
        <div className="absolute inset-x-4 top-4 rounded-button bg-bg-raised">
          <ErrorNotice
            text={errorText(t, query.error)}
            onRetry={() => void query.refetch()}
            retryLabel={t('common.retry')}
          />
        </div>
      ) : query.isSuccess && clusters.length === 0 ? (
        <p
          role="status"
          className="elevation-float pointer-events-none absolute left-1/2 top-4 w-max max-w-[calc(100%-32px)] -translate-x-1/2 rounded-button bg-bg-raised px-4 py-2 text-sub"
          data-testid="media-map-empty"
        >
          {t(view ? 'albums.map.emptyView' : 'albums.map.empty')}
        </p>
      ) : null}
    </div>
  )
}
