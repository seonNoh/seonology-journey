import { useTranslation } from 'react-i18next'
import { Pill } from '@/components/ui'
import { CATEGORIES, type CardCategory, type PlanCard } from '@/api/types'

interface Props {
  selected: CardCategory | 'all'
  onSelect: (c: CardCategory | 'all') => void
  cards: PlanCard[]
}

/** 50px 알약형 카테고리 바: `전체`, `일정`, `교통`, `숙소`, `식사`, `방문예정`, `기타` */
export function CategoryBar({ selected, onSelect, cards }: Props) {
  const { t } = useTranslation()
  const count = (c: CardCategory) => cards.filter((x) => x.category === c).length
  return (
    <div className="scroll-x flex gap-1 py-1" role="group" aria-label={t('plan.categoriesLabel')}>
      <Pill active={selected === 'all'} onClick={() => onSelect('all')} data-testid="cat-all">
        {t('plan.all')}
      </Pill>
      {CATEGORIES.map((c) => (
        <Pill key={c} active={selected === c} onClick={() => onSelect(c)} data-testid={`cat-${c}`}>
          {t(`category.short.${c}`)}
          <span className="font-mono text-caption text-gray-80">{count(c)}</span>
        </Pill>
      ))}
    </div>
  )
}
