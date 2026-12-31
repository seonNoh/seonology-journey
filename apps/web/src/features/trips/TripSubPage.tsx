import type { ReactNode } from 'react'
import { HeaderPortal } from '@/components/HeaderSlots'
import { PresenceDots } from '@/components/PresenceDots'
import { useTripCtx } from '@/features/realtime/TripContext'
import { TripNav } from './TripNav'

/** 지출, 준비물처럼 한 칸으로 된 여행 하위 화면의 틀 */
export function TripSubPage({ children }: { children: ReactNode }) {
  const { trip, tripId, room } = useTripCtx()
  return (
    <div className="mx-auto max-w-page lg:px-8">
      <HeaderPortal slot="title">{trip.title}</HeaderPortal>
      <HeaderPortal slot="right">
        <PresenceDots partner={room.partner} />
      </HeaderPortal>
      <h1 className="hidden truncate pb-4 pt-8 text-title-lg lg:block">{trip.title}</h1>
      <TripNav tripId={tripId} />
      <div className="mx-auto w-full max-w-[720px] px-4 py-6">{children}</div>
    </div>
  )
}
