import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiError } from '@/api/client'
import { useTripMutations, useTrips } from '@/api/trips'
import { forgetDeletedTrip, useDeletedTrips, type DeletedTrip } from '@/app/deletedTrips'
import { Card } from '@/components/Card'
import { ListRow } from '@/components/ListRow'
import { useToast } from '@/components/Toast'
import { Button } from '@/components/ui'
import { useErrorReporter } from '@/hooks/useErrorReporter'
import { formatDateDots, formatPeriod, todayIn } from '@/lib/format'

/** 이 브라우저에서 삭제한 여행을 되살린다. 서버에는 휴지통 목록이 없다 */
export function TrashSection() {
  const { t } = useTranslation()
  const { notify } = useToast()
  const report = useErrorReporter()
  const deleted = useDeletedTrips()
  const trips = useTrips()
  const { restore } = useTripMutations()

  // 다른 기기나 되돌리기로 이미 살아난 여행은 목록에서 뺀다
  const { data: live, isFetching } = trips
  useEffect(() => {
    if (!live || isFetching) return
    for (const x of deleted) if (live.some((y) => y.id === x.id)) forgetDeletedTrip(x.id)
  }, [live, isFetching, deleted])

  const run = (trip: DeletedTrip) =>
    restore.mutate(trip.id, {
      onSuccess: () => {
        forgetDeletedTrip(trip.id)
        notify(t('settings.trashRestored'), 'ok')
      },
      onError: (e) => {
        if (e instanceof ApiError && e.status === 404) {
          forgetDeletedTrip(trip.id)
          notify(t('settings.trashGone'), 'error')
          return
        }
        report(e, 'trip')
      },
    })

  return (
    <section
      id="sec-trash"
      aria-labelledby="sec-trash-title"
      className="flex flex-col gap-3 border-t border-line pt-6"
      data-testid="trash-section"
    >
      <h2 id="sec-trash-title" className="text-title">
        {t('settings.trash')}
      </h2>
      <p className="text-sub text-muted">{t('settings.trashHint')}</p>
      {deleted.length === 0 ? (
        <p className="text-body text-muted" data-testid="trash-empty">
          {t('settings.trashEmpty')}
        </p>
      ) : (
        <Card padded={false}>
          <ul className="divide-y divide-line">
            {deleted.map((x) => (
              <li key={x.id}>
                <ListRow
                  icon="trash-2"
                  title={x.title}
                  subtitle={[
                    x.start_date && x.end_date ? formatPeriod(x.start_date, x.end_date) : null,
                    t('settings.trashDeletedAt', {
                      date: formatDateDots(todayIn(undefined, new Date(x.deletedAt))),
                    }),
                  ]
                    .filter(Boolean)
                    .join(' · ')}
                  trailing={
                    <Button
                      variant="outline"
                      disabled={restore.isPending}
                      onClick={() => run(x)}
                      aria-label={`${x.title} ${t('settings.trashRestore')}`}
                      data-testid="trash-restore"
                    >
                      {t('settings.trashRestore')}
                    </Button>
                  }
                  testId="trash-item"
                />
              </li>
            ))}
          </ul>
        </Card>
      )}
    </section>
  )
}
