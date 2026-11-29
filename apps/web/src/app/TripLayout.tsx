import { Link, Outlet, useParams } from 'react-router'
import { useTranslation } from 'react-i18next'
import { useTrip } from '@/api/hooks'
import { ApiError } from '@/api/client'
import { Button, ErrorNotice, Spinner } from '@/components/ui'
import { TripContext } from '@/features/realtime/TripContext'
import { useTripRoom } from '@/features/realtime/useTripRoom'

/** 여정 경로 공통: 여정 조회와 실시간 방 연결을 한 번만 한다 */
export function TripLayout() {
  const { tripId } = useParams()
  const { t } = useTranslation()
  const q = useTrip(tripId)
  const room = useTripRoom(tripId)

  if (q.isLoading) return <Spinner label={t('common.loading')} />
  if (q.error instanceof ApiError && q.error.status === 404)
    return (
      <div className="mx-auto max-w-page px-4 py-12 lg:px-8">
        <h1 className="mb-4 text-card font-bold lg:text-h3">{t('trip.notFound')}</h1>
        <Link to="/">
          <Button variant="outline">{t('nav.home')}</Button>
        </Link>
      </div>
    )
  if (q.error || !q.data)
    return (
      <div className="mx-auto max-w-page px-4 py-12 lg:px-8">
        <ErrorNotice
          text={t('common.error')}
          onRetry={() => q.refetch()}
          retryLabel={t('common.retry')}
        />
      </div>
    )
  return (
    <TripContext.Provider
      value={{ tripId: q.data.trip.id, trip: q.data.trip, days: q.data.days, room }}
    >
      <Outlet />
    </TripContext.Provider>
  )
}
