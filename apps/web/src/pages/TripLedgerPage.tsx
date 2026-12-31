import { useTripCtx } from '@/features/realtime/TripContext'
import { ExpenseSection } from '@/features/trips/ExpenseSection'
import { TripSubPage } from '@/features/trips/TripSubPage'

/** 여행 지출 */
export function TripLedgerPage() {
  const { trip, tripId } = useTripCtx()
  return (
    <TripSubPage>
      <ExpenseSection tripId={tripId} tz={trip.timezone} />
    </TripSubPage>
  )
}
