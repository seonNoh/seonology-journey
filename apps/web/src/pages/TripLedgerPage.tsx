import { useTripCtx } from '@/features/realtime/TripContext'
import { BudgetDraftCard } from '@/features/trips/BudgetDraftCard'
import { ExpenseSection } from '@/features/trips/ExpenseSection'
import { TripBudgetOverview } from '@/features/trips/TripBudgetOverview'
import { TripSubPage } from '@/features/trips/TripSubPage'

const DAY_MS = 86_400_000

/** 여행 지출: 쓴 돈과 남은 돈, 예산 초안, 지출 목록 */
export function TripLedgerPage() {
  const { trip, tripId } = useTripCtx()
  const days = (Date.parse(trip.end_date) - Date.parse(trip.start_date)) / DAY_MS + 1
  return (
    <TripSubPage>
      <div className="flex flex-col gap-8" data-testid="trip-ledger-page">
        <TripBudgetOverview tripId={tripId} />
        <BudgetDraftCard tripId={tripId} days={days} />
        <ExpenseSection tripId={tripId} tz={trip.timezone} />
      </div>
    </TripSubPage>
  )
}
