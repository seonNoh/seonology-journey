import { useEffect, useId, useRef, useState, type ChangeEvent } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router'
import { useTranslation } from 'react-i18next'
import { ApiError } from '@/api/client'
import { importVisits, refreshVisits, usePrivateZones } from '@/api/places'
import { useMe } from '@/api/settings'
import { Card } from '@/components/Card'
import { Icon } from '@/components/Icon'
import { Progress } from '@/components/Progress'
import { Button, ErrorNotice, Spinner, Toggle } from '@/components/ui'
import { errorText } from '@/hooks/useErrorReporter'
import {
  countByYear,
  NO_PROGRESS,
  planBatches,
  sendBatches,
  type ImportBatch,
  type ImportProgress,
} from './batches'
import { SKIP_REASONS, type TimelineSummary } from './parse'
import { readTimeline } from './readTimeline'

type Problem = 'unreadable' | 'unsupported' | 'zones'
type Phase =
  | { kind: 'idle'; problem?: Problem }
  | { kind: 'reading' }
  | { kind: 'picked' }
  | { kind: 'sending' }
  | { kind: 'failed'; error: unknown }
  | { kind: 'done' }

const sum = (values: number[]) => values.reduce((a, b) => a + b, 0)
const linkClass = 'font-semibold text-brand-text underline'

/** 결과와 제외 이유를 적는 이름과 건수의 목록 */
function Counts({ rows, testId }: { rows: { label: string; count: number }[]; testId: string }) {
  const { t } = useTranslation()
  return (
    <dl className="flex flex-col divide-y divide-line" data-testid={testId}>
      {rows.map(({ label, count }) => (
        <div key={label} className="flex min-h-12 items-center justify-between gap-3">
          <dt className="min-w-0 text-body">{label}</dt>
          <dd className="shrink-0 text-body tabular-nums">{t('timeline.count', { count })}</dd>
        </div>
      ))}
    </dl>
  )
}

/**
 * 타임라인 파일을 이 브라우저에서 읽고, 고른 연도의 방문만 보낸다.
 * 지도를 넣지 않는다. 지도를 열면 보는 위치가 지도 서버로 나간다. 좌표는 화면, 저장소, 콘솔에도 남기지 않는다.
 */
export function TimelineImport() {
  const { t } = useTranslation()
  const id = useId()
  const qc = useQueryClient()
  const me = useMe()
  const zones = usePrivateZones()
  const input = useRef<HTMLInputElement>(null)
  const [phase, setPhase] = useState<Phase>({ kind: 'idle' })
  const [summary, setSummary] = useState<TimelineSummary | null>(null)
  const [years, setYears] = useState<ReadonlySet<number>>(new Set())
  const [plan, setPlan] = useState<ImportBatch[]>([])
  const [progress, setProgress] = useState<ImportProgress>(NO_PROGRESS)
  /** 화면을 떠나면 읽기를 멈추고 다음 묶음을 보내지 않는다 */
  const leaving = useRef(new AbortController())
  useEffect(() => {
    leaving.current = new AbortController()
    return () => leaving.current.abort()
  }, [])

  const sub = me.data?.sub

  const pick = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    // 같은 파일을 다시 고를 수 있게 비운다
    e.target.value = ''
    if (!file || !sub) return
    const { signal } = leaving.current
    setSummary(null)
    setYears(new Set())
    setPhase({ kind: 'reading' })
    // 구역을 모르고 읽으면 구역 안의 방문이 서버까지 나간다
    const latest = await zones.refetch()
    if (signal.aborted) return
    if (latest.isError || !latest.data) return setPhase({ kind: 'idle', problem: 'zones' })
    const result = await readTimeline(
      {
        file,
        sub,
        zones: latest.data.map(({ geom, radius_m }) => ({
          lat: geom.lat,
          lng: geom.lng,
          radius_m,
        })),
      },
      signal,
    )
    if (signal.aborted) return
    if (!result.ok) return setPhase({ kind: 'idle', problem: result.code })
    setSummary(result)
    setPhase({ kind: 'picked' })
  }

  const send = async (batches: ImportBatch[], from: ImportProgress) => {
    const { signal } = leaving.current
    setPhase({ kind: 'sending' })
    const { progress: last, error } = await sendBatches(
      batches,
      from,
      importVisits,
      setProgress,
      () => signal.aborted,
    )
    if (last.done > 0) void refreshVisits(qc)
    if (signal.aborted) return
    if (error === undefined) {
      // 다 보낸 좌표는 더 가지고 있지 않는다
      setPlan([])
      setSummary((s) => s && { ...s, visits: [] })
    }
    setPhase(error === undefined ? { kind: 'done' } : { kind: 'failed', error })
  }
  const start = () => {
    if (!summary) return
    const batches = planBatches(summary.visits, years)
    setPlan(batches)
    setProgress(NO_PROGRESS)
    void send(batches, NO_PROGRESS)
  }

  const counts = summary ? countByYear(summary.visits) : []
  const picked = sum(counts.filter((c) => years.has(c.year)).map((c) => c.count))
  const allPicked = counts.length > 0 && counts.every((c) => years.has(c.year))
  const skipped = summary ? sum(Object.values(summary.skipped)) : 0
  const busy = phase.kind === 'reading' || phase.kind === 'sending'
  const problem = phase.kind === 'idle' ? phase.problem : undefined
  const loadFailed = (me.isError && !me.data) || (zones.isError && !zones.data)

  return (
    <div className="flex flex-col gap-6">
      <section className="flex flex-col gap-3">
        <p className="text-body">{t('timeline.intro')}</p>
        <ul className="flex list-disc flex-col gap-1 pl-5 text-sub text-muted">
          <li>{t('timeline.privacy.local')}</li>
          <li>{t('timeline.privacy.sent')}</li>
          <li>{t('timeline.privacy.excluded')}</li>
        </ul>
        {zones.data ? (
          <p className="text-sub text-muted" data-testid="timeline-zones">
            {t(zones.data.length > 0 ? 'timeline.zones' : 'timeline.noZones', {
              count: zones.data.length,
            })}{' '}
            <Link to="/settings#sec-zones" className={linkClass}>
              {t('timeline.zonesLink')}
            </Link>
          </p>
        ) : null}
      </section>

      {loadFailed && !problem ? (
        <ErrorNotice
          text={t('timeline.problem.zones')}
          onRetry={() => {
            void me.refetch()
            void zones.refetch()
          }}
          retryLabel={t('common.retry')}
        />
      ) : null}
      {problem ? <ErrorNotice text={t(`timeline.problem.${problem}`)} /> : null}

      {phase.kind === 'idle' || phase.kind === 'picked' || phase.kind === 'done' ? (
        <div>
          <input
            ref={input}
            type="file"
            accept=".json,application/json"
            className="sr-only"
            tabIndex={-1}
            aria-hidden
            onChange={(e) => void pick(e)}
            data-testid="timeline-file"
          />
          <Button
            variant={phase.kind === 'idle' ? 'primary' : 'outline'}
            disabled={!sub || !zones.data}
            onClick={() => input.current?.click()}
            data-testid="timeline-pick"
          >
            <Icon name="file-text" size={20} />
            {t(phase.kind === 'idle' ? 'timeline.pick' : 'timeline.pickOther')}
          </Button>
        </div>
      ) : null}

      {phase.kind === 'reading' ? <Spinner label={t('timeline.reading')} /> : null}

      {summary && phase.kind !== 'done' && summary.visits.length === 0 ? (
        <p className="text-title" role="status" data-testid="timeline-empty">
          {t('timeline.empty')}
        </p>
      ) : null}

      {summary && phase.kind !== 'done' && counts.length > 0 ? (
        <section aria-labelledby={`${id}-years`} className="flex flex-col gap-3">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <h2 id={`${id}-years`} className="text-title">
              {t('timeline.years')}
            </h2>
            <Button
              size="sm"
              disabled={phase.kind !== 'picked'}
              onClick={() => setYears(new Set(allPicked ? [] : counts.map((c) => c.year)))}
              data-testid="timeline-all"
            >
              {t(allPicked ? 'timeline.none' : 'timeline.all')}
            </Button>
          </div>
          <Card padded={false}>
            <ul className="divide-y divide-line" data-testid="timeline-years">
              {counts.map(({ year, count }) => (
                <li
                  key={year}
                  className="flex min-h-14 items-center justify-between gap-3 px-4"
                  data-testid={`timeline-year-${year}`}
                >
                  <span className="text-body font-semibold">{t('timeline.year', { year })}</span>
                  <span className="ml-auto text-body tabular-nums text-muted">
                    {t('timeline.count', { count })}
                  </span>
                  <Toggle
                    checked={years.has(year)}
                    disabled={phase.kind !== 'picked'}
                    label={t('timeline.include', { year })}
                    onChange={(on) =>
                      setYears((cur) => {
                        const next = new Set(cur)
                        if (on) next.add(year)
                        else next.delete(year)
                        return next
                      })
                    }
                  />
                </li>
              ))}
            </ul>
          </Card>
          {phase.kind === 'picked' ? (
            <Button
              variant="primary"
              className="self-start"
              disabled={picked === 0}
              onClick={start}
              data-testid="timeline-send"
            >
              {t('timeline.send', { count: picked })}
            </Button>
          ) : null}
        </section>
      ) : null}

      {phase.kind === 'sending' || phase.kind === 'failed' ? (
        <Progress
          value={progress.done}
          max={plan.length}
          label={t('timeline.sending')}
          valueText={t('timeline.sent', {
            done: sum(plan.slice(0, progress.done).map((b) => b.visits.length)),
            total: sum(plan.map((b) => b.visits.length)),
          })}
        />
      ) : null}
      {phase.kind === 'failed' ? (
        <ErrorNotice
          text={
            phase.error instanceof ApiError ? errorText(t, phase.error) : t('timeline.problem.send')
          }
          onRetry={() => void send(plan, progress)}
          retryLabel={t('timeline.resume')}
        />
      ) : null}

      {phase.kind === 'done' && summary ? (
        <section className="flex flex-col gap-3" role="status" data-testid="timeline-done">
          <h2 className="text-title">{t('timeline.done')}</h2>
          <Counts
            testId="timeline-result"
            rows={[
              { label: t('timeline.result.created'), count: progress.created },
              {
                label: t('timeline.result.duplicates'),
                count: progress.duplicates + summary.duplicates,
              },
              { label: t('timeline.result.skipped'), count: progress.skipped_private + skipped },
            ]}
          />
          <Link to="/places" className={linkClass}>
            {t('timeline.openPlaces')}
          </Link>
        </section>
      ) : null}

      {summary && !busy && skipped > 0 ? (
        <section aria-labelledby={`${id}-skipped`} className="flex flex-col gap-1">
          <h2 id={`${id}-skipped`} className="text-title">
            {t('timeline.skippedTitle')}
          </h2>
          <Counts
            testId="timeline-skipped"
            rows={SKIP_REASONS.filter((r) => summary.skipped[r] > 0).map((r) => ({
              label: t(`timeline.skipped.${r}`),
              count: summary.skipped[r],
            }))}
          />
        </section>
      ) : null}
    </div>
  )
}
