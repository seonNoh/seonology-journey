import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { useVisitList } from '@/api/places'
import type { Place, PlaceCandidate, ReviewItem, Visit } from '@/api/types'
import { Chip } from '@/components/Chip'
import { ErrorNotice, Skeleton } from '@/components/ui'
import { GoogleAttribution } from '@/features/places/Attribution'
import { localName } from '@/features/places/placeMeta'
import { PlaceSearchField } from '@/features/plan/PlaceSearchField'
import { formatDateTime, formatTime } from '@/lib/format'
import type { CardChoice } from './useReviewActions'

export interface SuggestedVisit {
  visit?: Visit
  /** 목록을 끝까지 읽었지만 없거나 읽지 못했다 */
  failed: boolean
  retry: () => void
}

/** 방문 한 건을 읽는 API가 없어 제안 상태의 목록에서 찾는다. 확인할 방문이 아니면 아무것도 읽지 않는다 */
export function useSuggestedVisit(item: ReviewItem | undefined): SuggestedVisit {
  const id = item?.kind === 'visit' ? item.id : undefined
  const list = useVisitList({ state: 'suggested' }, 100, id !== undefined)
  const visit = id ? list.data?.pages.flatMap((p) => p.items).find((v) => v.id === id) : undefined
  const { hasNextPage, isFetching, isError, fetchNextPage, refetch } = list
  const searching = id !== undefined && !visit && hasNextPage && !isError
  useEffect(() => {
    if (searching && !isFetching) void fetchNextPage()
  }, [searching, isFetching, fetchNextPage])
  return {
    visit,
    failed: id !== undefined && !visit && !isFetching && !searching,
    retry: () => void refetch(),
  }
}

/** 저장된 장소로 바로 연결할 수 있는 후보만 3곳까지 쓴다 */
export const visitCandidates = (visit: Visit | undefined): PlaceCandidate[] =>
  (visit?.candidates ?? []).filter((c) => c.catalog_id).slice(0, 3)

/** 확정하면 연결할 장소. 고르지 않았으면 이미 정해진 장소, 그다음은 가장 비슷한 후보이다 */
export const visitTarget = (visit: Visit, choice: CardChoice): string | null =>
  choice.place_id !== undefined
    ? choice.place_id
    : (visit.place_id ?? visitCandidates(visit)[0]?.catalog_id ?? null)

/** 방문의 시각과 장소 후보 */
export function VisitBody({
  suggested: { visit, failed, retry },
  choice,
  onChoice,
}: {
  suggested: SuggestedVisit
  choice: CardChoice
  onChoice: (choice: CardChoice) => void
}) {
  const { t, i18n } = useTranslation()
  if (failed)
    return (
      <ErrorNotice
        text={t('review.visit.missing')}
        onRetry={retry}
        retryLabel={t('common.retry')}
      />
    )
  if (!visit) return <Skeleton className="h-20" />

  const candidates = visitCandidates(visit)
  const target = visitTarget(visit, choice)
  const known = candidates.some((c) => c.catalog_id === visit.place_id)
  const pick = (place_id: string | null) => onChoice({ ...choice, place_id })
  return (
    <div className="flex flex-col gap-2">
      <p className="text-sub text-muted" data-testid="review-visit-time">
        {[
          `${formatDateTime(visit.arrived_at, visit.timezone)}${
            visit.left_at ? ` – ${formatTime(visit.left_at, visit.timezone)}` : ''
          }`,
          t(`review.visit.source.${visit.source}`),
        ].join(' · ')}
      </p>
      {candidates.length > 0 || visit.place_id ? (
        <>
          <p className="text-sub text-muted">{t('review.visit.pick')}</p>
          <div className="flex flex-wrap gap-2" data-testid="review-places">
            {visit.place_id && !known ? (
              <Chip
                selected={target === visit.place_id}
                onClick={() => pick(visit.place_id ?? null)}
              >
                {visit.place_name}
              </Chip>
            ) : null}
            {candidates.map((c) => (
              <Chip
                key={c.catalog_id}
                selected={target === c.catalog_id}
                onClick={() => pick(c.catalog_id ?? null)}
                data-testid="review-place"
              >
                {localName(c.name, i18n.language)}
              </Chip>
            ))}
            <Chip
              selected={target === null}
              onClick={() => pick(null)}
              data-testid="review-place-none"
            >
              {t('review.visit.none')}
            </Chip>
          </div>
        </>
      ) : (
        <p className="text-body">{t('review.visit.noCandidate')}</p>
      )}
    </div>
  )
}

/** 좌표를 찾지 못한 일정 카드. 장소를 검색해 고르면 바로 저장한다 */
export function CardPlaceBody({ onPick }: { onPick: (place: Place) => void }) {
  const { t } = useTranslation()
  return (
    <div className="flex flex-col gap-2" data-testid="review-card-place">
      <p className="text-sub text-muted">{t('review.cardPlace.body')}</p>
      <PlaceSearchField country={undefined} onPick={onPick} />
      <GoogleAttribution />
    </div>
  )
}
