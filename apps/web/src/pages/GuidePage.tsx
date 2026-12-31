import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useCards } from '@/api/hooks'
import { HeaderPortal } from '@/components/HeaderSlots'
import { PresenceDots } from '@/components/PresenceDots'
import { TwoPane } from '@/components/TwoPane'
import { useMediaQuery } from '@/hooks/useMediaQuery'
import { GuidePanel } from '@/features/guide/GuidePanel'
import type { Position } from '@/features/guide/useGeolocation'
import { PlanMap } from '@/features/plan/PlanMap'
import { useTripCtx } from '@/features/realtime/TripContext'
import { useDeletedIds } from '@/features/trips/deferredDelete'
import { TripNav } from '@/features/trips/TripNav'

/** 주변 지도: 현재 동선, 다음 교통편 출발, 반경 안의 후보, 현지어 주소. 좁으면 지도 아래에, 넓으면 나란히 둔다 */
export function GuidePage() {
  const { t } = useTranslation()
  const { trip, tripId, room } = useTripCtx()
  const wide = useMediaQuery('(min-width: 640px)')
  const deleted = useDeletedIds()
  const all = useCards(tripId).data
  const cards = useMemo(() => (all ?? []).filter((c) => !deleted.has(c.id)), [all, deleted])
  const [me, setMe] = useState<Position | null>(null)

  const map = (className: string) => (
    <PlanMap cards={cards} partner={room.partner} me={me} className={className} />
  )
  const panel = (
    <div className="p-4">
      <GuidePanel trip={trip} cards={cards} room={room} onPosition={setMe} />
    </div>
  )
  return (
    <div className="mx-auto max-w-page lg:px-8">
      <HeaderPortal slot="title">{trip.title}</HeaderPortal>
      <HeaderPortal slot="right">
        <PresenceDots partner={room.partner} />
      </HeaderPortal>
      <h1 className="hidden truncate pb-4 pt-8 text-title-lg lg:block">{trip.title}</h1>
      <TripNav tripId={tripId} />
      <h2 className="sr-only">{t('nav.guide')}</h2>
      <TwoPane
        left={
          <>
            {wide ? null : map('h-[42dvh] w-full border-b border-line')}
            {panel}
          </>
        }
        right={
          wide ? (
            <div className="sticky top-[calc(var(--bar-h)+var(--safe-top))] h-[calc(100dvh-var(--bar-h)-var(--safe-top)-48px)] p-4 lg:pr-0">
              {map('h-full w-full overflow-hidden rounded-card border border-line')}
            </div>
          ) : null
        }
      />
    </div>
  )
}
