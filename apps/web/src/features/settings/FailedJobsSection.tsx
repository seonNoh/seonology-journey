import { useTranslation } from 'react-i18next'
import { useFailedJobs, useRetryJob } from '@/api/hooks'
import type { FailedJob } from '@/api/types'
import { Button, ErrorNotice, Spinner } from '@/components/ui'
import { useToast } from '@/components/Toast'
import { useErrorReporter } from '@/hooks/useErrorReporter'
import { formatDateTime } from '@/lib/format'

/** 서버가 보내는 작업 유형 이름을 화면 문구 키로 옮긴다. 모르는 유형은 원래 이름을 그대로 보인다 */
const TYPE_KEY: Record<string, string> = {
  'media.analyze': 'mediaAnalyze',
  'media.extract_exif': 'mediaExtractExif',
  'media.curate_album': 'mediaCurateAlbum',
  'media.curate_result': 'mediaCurateResult',
  'media.delete_objects': 'mediaDeleteObjects',
  'calendar.sync_card': 'calendarSyncCard',
  'calendar.move_event': 'calendarMoveEvent',
  'calendar.finish_transition': 'calendarFinishTransition',
  'push.context_alert': 'pushContextAlert',
}

export function jobTypeLabel(t: (k: string) => string, jobType: string): string {
  const key = TYPE_KEY[jobType]
  return key ? t(`jobs.type.${key}`) : `${t('jobs.type.other')} (${jobType})`
}

/** 자동 재시도가 끝나 `dead`가 된 작업의 원인과 재시도 버튼(설계서 7.1) */
export function FailedJobsSection({ tripId, tz }: { tripId: string; tz: string }) {
  const { t } = useTranslation()
  const { notify } = useToast()
  const report = useErrorReporter()
  const q = useFailedJobs(tripId)
  const retry = useRetryJob(tripId)
  const jobs: FailedJob[] = q.data ?? []

  const run = (job: FailedJob) =>
    retry.mutate(job.id, {
      onSuccess: () => notify(t('jobs.retried'), 'ok'),
      onError: (e) => report(e, 'trip'),
    })

  return (
    <section
      id="sec-jobs"
      aria-labelledby="sec-jobs-title"
      className="flex flex-col gap-3 border-t border-line pt-6"
      data-testid="failed-jobs-section"
    >
      <h2 id="sec-jobs-title" className="text-head font-medium lg:text-h2">
        {t('jobs.title')}
      </h2>
      <p className="text-body text-gray-80">{t('jobs.body')}</p>
      {q.isLoading ? (
        <Spinner label={t('common.loading')} />
      ) : q.error ? (
        <ErrorNotice
          text={t('common.error')}
          onRetry={() => q.refetch()}
          retryLabel={t('common.retry')}
        />
      ) : jobs.length === 0 ? (
        <p className="text-sub text-gray-80" data-testid="failed-jobs-empty">
          {t('jobs.empty')}
        </p>
      ) : (
        <ul className="flex flex-col gap-3" data-testid="failed-jobs">
          {jobs.map((j) => (
            <li
              key={j.id}
              className="flex flex-wrap items-start justify-between gap-3 rounded-card border border-line-soft p-3"
              data-testid="failed-job"
            >
              <div className="min-w-0 flex-1">
                <p className="text-body font-medium">{jobTypeLabel(t, j.jobType)}</p>
                <p className="text-sub text-danger" data-testid="failed-job-reason">
                  {t(`jobs.reason.${j.reason}`)}
                </p>
                <p className="font-mono text-caption text-gray-80">
                  {t('jobs.attempts', { count: j.attempts })} · {formatDateTime(j.updatedAt, tz)}
                </p>
              </div>
              <Button
                variant="outline"
                disabled={retry.isPending}
                onClick={() => run(j)}
                data-testid="failed-job-retry"
              >
                {t('jobs.retry')}
              </Button>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
