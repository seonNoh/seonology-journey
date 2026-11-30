import { useTranslation } from 'react-i18next'
import type { PlanCard, TripDay } from '@/api/types'
import { CATEGORY_DOT_CLASS } from '@/lib/cardMeta'
import { formatTime, monthDay, weekdayShort } from '@/lib/format'
import { groupByDay, timelineOrder } from '@/lib/planModel'
import { CardTile } from './CardTile'

/**
 * 시간축: mobilekit `.timeline.timed`
 * 좌측 패딩 80px, 시각 열 70px 우측 정렬, 2px 수직선, 12px 카테고리 점과 3px #fff 테두리.
 */
function TimelineList({ cards, onOpen }: { cards: PlanCard[]; onOpen: (c: PlanCard) => void }) {
  return (
    <ol className="relative py-6 pl-[80px] before:absolute before:inset-y-0 before:left-[80px] before:z-[1] before:w-0.5 before:bg-line before:content-['']">
      {cards.map((c) => (
        <li key={c.id} className="relative mb-10 last:mb-0" data-testid="timeline-item">
          <span className="absolute -left-[80px] top-1/2 z-20 w-[70px] -translate-y-1/2 text-right font-mono text-caption leading-6">
            {formatTime(c.start_at, c.timezone)}
          </span>
          <span
            aria-hidden
            className={`absolute -left-[5px] top-1/2 z-10 -mt-1.5 h-3 w-3 rounded-full shadow-[0_0_0_3px_var(--color-white)] ${CATEGORY_DOT_CLASS[c.category]}`}
          />
          <div className="pl-5">
            <CardTile card={c} onOpen={onOpen} showTime={false} />
          </div>
        </li>
      ))}
    </ol>
  )
}

interface Props {
  cards: PlanCard[]
  days: TripDay[]
  /** 전체 보기이면 일차별로 구분선을 넣는다 */
  groupDays: boolean
  onOpen: (c: PlanCard) => void
}

export function Timeline({ cards, days, groupDays, onOpen }: Props) {
  const { t, i18n } = useTranslation()
  if (!groupDays)
    return (
      <div data-testid="timeline">
        <TimelineList cards={timelineOrder(cards)} onOpen={onOpen} />
      </div>
    )
  return (
    <div className="flex flex-col gap-6" data-testid="timeline">
      {groupByDay(cards, days).map((g) => (
        <section key={g.key}>
          <h2 className="border-t border-line pt-4 text-head font-medium lg:text-h2">
            {g.day ? (
              <>
                Day {g.day.day_number}{' '}
                <span className="font-mono text-sub font-normal text-gray-80">
                  {monthDay(g.day.travel_date)} {weekdayShort(g.day.travel_date, i18n.language)}
                  {g.day.region_label ? ` · ${g.day.region_label}` : ''}
                </span>
              </>
            ) : (
              t('plan.unassigned')
            )}
          </h2>
          <TimelineList cards={g.cards} onOpen={onOpen} />
        </section>
      ))}
    </div>
  )
}
