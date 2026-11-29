import { useState } from 'react'
import { Navigate } from 'react-router'
import { useTranslation } from 'react-i18next'
import { useCards } from '@/api/hooks'
import { HeaderPortal } from '@/components/HeaderSlots'
import { PresenceDots } from '@/components/PresenceDots'
import { useIsDesktop } from '@/hooks/useMediaQuery'
import { GuidePanel } from '@/features/guide/GuidePanel'
import type { Position } from '@/features/guide/useGeolocation'
import { PlanMap } from '@/features/plan/PlanMap'
import { useTripCtx } from '@/features/realtime/TripContext'

/** 모바일 `주변 지도` 탭: 현재 동선, 다음 교통편 출발, 반경 내 후보, 현지어 주소 시트(설계서 8.3) */
export function GuidePage() {
  const { t } = useTranslation()
  const { trip, tripId, room } = useTripCtx()
  const isDesktop = useIsDesktop()
  const cards = useCards(tripId).data ?? []
  const [me, setMe] = useState<Position | null>(null)
  if (isDesktop) return <Navigate to={`/trips/${tripId}`} replace />
  return (
    <div className="flex flex-col">
      <HeaderPortal slot="title">{t('nav.guide')}</HeaderPortal>
      <HeaderPortal slot="right">
        <PresenceDots partner={room.partner} />
      </HeaderPortal>
      <PlanMap
        cards={cards}
        partner={room.partner}
        me={me}
        className="h-[42dvh] w-full border-b border-line"
      />
      <div className="p-4">
        <GuidePanel trip={trip} cards={cards} room={room} onPosition={setMe} />
      </div>
    </div>
  )
}
