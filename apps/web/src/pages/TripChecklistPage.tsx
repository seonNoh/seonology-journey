import { useTripCtx } from '@/features/realtime/TripContext'
import { ChecklistSection } from '@/features/trips/ChecklistSection'
import { TripSubPage } from '@/features/trips/TripSubPage'

/** 여행 준비물 */
export function TripChecklistPage() {
  const { tripId } = useTripCtx()
  return (
    <TripSubPage>
      <ChecklistSection tripId={tripId} />
    </TripSubPage>
  )
}
