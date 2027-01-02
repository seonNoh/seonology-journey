import { useEffect, useState } from 'react'
import { useMediaDetail } from '@/api/media'
import type { MediaItem } from '@/api/types'
import { useDeletedIds } from '@/features/trips/deletedIds'
import { useErrorReporter } from '@/hooks/useErrorReporter'
import { Lightbox } from '../Lightbox'
import { MediaMapView } from '../map/MediaMapView'

/** 사진 지도. 사진을 눌러도 지도의 위치가 남도록 그 위에 크게 보기를 연다 */
export function MapSection({
  tripId,
  cardTitle,
  tz,
}: {
  tripId?: string
  cardTitle: (m: MediaItem) => string | undefined
  tz: string
}) {
  const report = useErrorReporter()
  const hidden = useDeletedIds()
  const [openId, setOpenId] = useState<string>()
  const { data, error } = useMediaDetail(openId)
  useEffect(() => {
    if (!error) return
    report(error, 'media')
    setOpenId(undefined)
  }, [error, report])
  const shown = openId && data?.media.id === openId && !hidden.has(openId)
  return (
    <>
      <MediaMapView
        tripId={tripId}
        onOpen={setOpenId}
        className="h-[calc(100dvh-var(--bar-h)-var(--float-bottom)-200px)] min-h-[320px] w-full overflow-hidden rounded-card border border-line"
      />
      {shown ? (
        <Lightbox
          items={[{ ...data.media, variants: data.variants }]}
          index={0}
          onIndex={() => {}}
          onClose={() => setOpenId(undefined)}
          cardTitle={cardTitle}
          tz={tz}
        />
      ) : null}
    </>
  )
}
