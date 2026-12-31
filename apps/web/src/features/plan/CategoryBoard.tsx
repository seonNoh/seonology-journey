import { useTranslation } from 'react-i18next'
import type { PlanCard } from '@/api/types'
import { CATEGORY_DOT_CLASS } from '@/lib/cardMeta'
import { groupByCategory } from '@/lib/planModel'
import { CardTile } from './CardTile'

/** 카테고리 보드: 카테고리마다 구역을 만들어 카드를 늘어놓는다 */
export function CategoryBoard({
  cards,
  onOpen,
  selectedId,
}: {
  cards: PlanCard[]
  onOpen: (c: PlanCard) => void
  selectedId?: string | null
}) {
  const { t } = useTranslation()
  return (
    <div className="flex flex-col gap-9" data-testid="board">
      {groupByCategory(cards).map((g) => (
        <section
          key={g.category}
          aria-labelledby={`board-${g.category}`}
          data-testid={`board-${g.category}`}
        >
          <h2
            id={`board-${g.category}`}
            className="mb-3 flex items-center gap-2 border-t border-line pt-4 text-title font-medium"
          >
            <span
              aria-hidden
              className={`h-3 w-3 rounded-pill ${CATEGORY_DOT_CLASS[g.category]}`}
            />
            {t(`category.full.${g.category}`)}
            <span className="font-mono text-sub font-normal text-muted">{g.cards.length}</span>
          </h2>
          <div className="grid gap-3">
            {g.cards.map((c) => (
              <CardTile key={c.id} card={c} onOpen={onOpen} selected={c.id === selectedId} />
            ))}
          </div>
        </section>
      ))}
    </div>
  )
}
