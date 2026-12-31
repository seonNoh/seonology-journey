import { useDroppable } from '@dnd-kit/core'
import { useTranslation } from 'react-i18next'
import type { TripDay } from '@/api/types'
import type { DaySelection } from '@/lib/planModel'
import { monthDay, weekdayShort } from '@/lib/format'

interface ChipProps {
  id: string
  active: boolean
  onSelect: () => void
  droppable: boolean
  children: React.ReactNode
  testId: string
}

function Chip({ id, active, onSelect, droppable, children, testId }: ChipProps) {
  const { setNodeRef, isOver } = useDroppable({ id: `day:${id}`, disabled: !droppable })
  return (
    <button
      ref={setNodeRef}
      type="button"
      data-testid={testId}
      data-over={isOver ? 'true' : undefined}
      aria-pressed={active}
      onClick={onSelect}
      className={`flex min-h-[56px] shrink-0 flex-col items-center justify-center rounded-pill border px-4 text-center ${
        active ? 'border-brand-text text-brand-text' : 'border-line text-text hover:bg-bg-weak'
      } ${isOver ? 'bg-brand-weak' : 'bg-bg-raised'}`}
    >
      {children}
    </button>
  )
}

interface DayStripProps {
  days: TripDay[]
  selected: DaySelection
  onSelect: (s: DaySelection) => void
  counts: Map<string, number>
  total: number
}

/** 일자 스트립: `전체`, `Day 1..N`, `미배정 후보`. 일차 칸은 카드를 끌어 놓는 대상이다 */
export function DayStrip({ days, selected, onSelect, counts, total }: DayStripProps) {
  const { t, i18n } = useTranslation()
  return (
    <div className="scroll-x flex gap-2 py-2" role="group" aria-label={t('plan.daysLabel')}>
      <Chip
        id="all"
        testId="day-all"
        active={selected === 'all'}
        onSelect={() => onSelect('all')}
        droppable={false}
      >
        <span className="text-sub font-medium">{t('plan.all')}</span>
        <span className="font-mono text-caption">{total}</span>
      </Chip>
      {days.map((d) => (
        <Chip
          key={d.id}
          id={d.id}
          testId={`day-${d.day_number}`}
          active={selected === d.id}
          onSelect={() => onSelect(d.id)}
          droppable
        >
          <span className="text-sub font-medium">Day {d.day_number}</span>
          <span className="font-mono text-caption">
            {monthDay(d.travel_date)} {weekdayShort(d.travel_date, i18n.language)} ·{' '}
            {counts.get(d.id) ?? 0}
          </span>
        </Chip>
      ))}
      <Chip
        id="unassigned"
        testId="day-unassigned"
        active={selected === 'unassigned'}
        onSelect={() => onSelect('unassigned')}
        droppable
      >
        <span className="text-sub font-medium">{t('plan.unassigned')}</span>
        <span className="font-mono text-caption">{counts.get('unassigned') ?? 0}</span>
      </Chip>
    </div>
  )
}
