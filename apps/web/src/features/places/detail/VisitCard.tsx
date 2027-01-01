import { useTranslation } from 'react-i18next'
import { useVisitMutations } from '@/api/places'
import type { Visit, VisitDish } from '@/api/types'
import { Card } from '@/components/Card'
import { Icon } from '@/components/Icon'
import { useMoneyText } from '@/components/TransactionRow'
import { Badge, Button } from '@/components/ui'
import { formatLongDate, formatTime } from '@/lib/format'
import { jpy } from '@/lib/money'
import { Stars } from '../Stars'
import { AGAIN } from './RatingSheet'
import { verdictOf } from './text'
import type { People } from './usePeople'
import { usePlaceReport } from './usePlaceReport'

const ICON_BUTTON =
  'motion-press flex h-12 w-12 shrink-0 items-center justify-center rounded-pill text-text-sub hover:bg-bg-weak active:bg-bg-soft'

export const dishName = (d: { name: string; name_ko?: string | null }, lang: string): string =>
  (lang.startsWith('ja') ? null : d.name_ko) || d.name

/** 메뉴 한 줄. 좋음과 아쉬움은 바로 저장하고, 고른 것을 다시 누르면 지운다 */
function DishRow({
  placeId,
  dish,
  people,
  onEdit,
}: {
  placeId: string
  dish: VisitDish
  people: People
  onEdit: () => void
}) {
  const { t, i18n } = useTranslation()
  const money = useMoneyText()
  const report = usePlaceReport(placeId)
  const { patchDish } = useVisitMutations(placeId)
  const name = dishName(dish, i18n.language)
  const mine = verdictOf(dish, people.mySub)
  // 상대의 평가만 글자로 적는다. 내 평가는 눌린 버튼이다
  const others = [
    ...dish.liked_by
      .filter((s) => s !== people.mySub)
      .map((s) => t('places.dish.goodOf', { name: people.nameOf(s) })),
    ...dish.disliked_by
      .filter((s) => s !== people.mySub)
      .map((s) => t('places.dish.badOf', { name: people.nameOf(s) })),
  ]
  const judge = async (verdict: 1 | -1) => {
    // 버전이 오르기 전에 다시 보내지 않는다
    if (patchDish.isPending) return
    try {
      await patchDish.mutateAsync({
        id: dish.id,
        body: { version: dish.version, verdict: mine === verdict ? 0 : verdict },
      })
    } catch (e) {
      report(e)
    }
  }
  const button = (verdict: 1 | -1) => {
    const on = mine === verdict
    return (
      <button
        type="button"
        aria-pressed={on}
        aria-disabled={patchDish.isPending}
        aria-label={`${name} ${t(verdict === 1 ? 'places.dish.good' : 'places.dish.bad')}`}
        onClick={() => void judge(verdict)}
        data-testid={verdict === 1 ? 'dish-good' : 'dish-bad'}
        className={`motion-press flex h-12 w-12 shrink-0 items-center justify-center rounded-pill ${
          on ? 'bg-text text-bg' : 'text-text-sub hover:bg-bg-weak active:bg-bg-soft'
        }`}
      >
        <Icon name={verdict === 1 ? 'thumbs-up' : 'thumbs-down'} size={20} />
      </button>
    )
  }
  return (
    <li className="flex items-center gap-1 py-1" data-testid="visit-dish">
      <div className="min-w-0 flex-1">
        <p className="text-body">
          {name}
          {dish.price ? (
            <span className="whitespace-nowrap text-sub tabular-nums text-muted">
              {` · ${money(dish.price)}`}
            </span>
          ) : null}
        </p>
        {others.length || dish.comment ? (
          <p className="text-sub text-muted">
            {[...others, dish.comment].filter(Boolean).join(' · ')}
          </p>
        ) : null}
      </div>
      {button(1)}
      {button(-1)}
      <button
        type="button"
        aria-label={t('places.dish.editOne', { name })}
        onClick={onEdit}
        className={ICON_BUTTON}
        data-testid="dish-edit"
      >
        <Icon name="pencil" size={20} />
      </button>
    </li>
  )
}

/** 방문 한 번의 기록: 시각, 함께 간 사람, 지출, 두 사람의 평가, 메뉴 */
export function VisitCard({
  placeId,
  visit,
  people,
  onEdit,
  onRate,
  onAddDish,
  onEditDish,
}: {
  placeId: string
  visit: Visit
  people: People
  onEdit: () => void
  onRate: () => void
  onAddDish: () => void
  onEditDish: (dish: VisitDish) => void
}) {
  const { t, i18n } = useTranslation()
  const money = useMoneyText()
  const date = formatLongDate(visit.visited_on, i18n.language)
  const rated = visit.ratings.some((r) => r.user_sub === people.mySub)
  return (
    <Card as="li" className="flex flex-col gap-3" data-testid="visit-card" data-visit-id={visit.id}>
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1">
          <h3 className="text-body font-semibold">
            {date} {formatTime(visit.arrived_at, visit.timezone)}
          </h3>
          <p className="text-sub tabular-nums text-muted">
            {[
              visit.visitors.map(people.nameOf).join(', '),
              visit.spent_minor_jpy != null ? money(jpy(visit.spent_minor_jpy)) : null,
            ]
              .filter(Boolean)
              .join(' · ')}
          </p>
        </div>
        {visit.source === 'manual' ? null : (
          <Badge className="mt-3">{t(`places.visit.source.${visit.source}`)}</Badge>
        )}
        <button
          type="button"
          aria-label={t('places.visit.editOne', { date })}
          onClick={onEdit}
          className={ICON_BUTTON}
          data-testid="visit-edit"
        >
          <Icon name="pencil" size={20} />
        </button>
      </div>
      {visit.note ? <p className="whitespace-pre-wrap text-body">{visit.note}</p> : null}
      {visit.ratings.length > 0 ? (
        <ul className="flex flex-col gap-1">
          {visit.ratings.map((r) => {
            const again = AGAIN.find((a) => a.value === r.again)
            return (
              <li
                key={r.user_sub}
                className="flex flex-wrap items-center gap-x-2 text-sub"
                data-testid="visit-rating"
              >
                <span className="font-semibold">{people.nameOf(r.user_sub)}</span>
                <Stars value={r.stars} />
                {again ? <span>{t(`places.again.${again.key}`)}</span> : null}
                {r.comment ? <span className="text-muted">{r.comment}</span> : null}
              </li>
            )
          })}
        </ul>
      ) : null}
      {visit.dishes.length > 0 ? (
        <ul className="divide-y divide-line border-y border-line">
          {visit.dishes.map((d) => (
            <DishRow
              key={d.id}
              placeId={placeId}
              dish={d}
              people={people}
              onEdit={() => onEditDish(d)}
            />
          ))}
        </ul>
      ) : null}
      <div className="flex flex-wrap gap-2">
        <Button onClick={onRate} data-testid="visit-rate">
          <Icon name="star" size={20} />
          {t(rated ? 'places.visit.rateAgain' : 'places.visit.rate')}
        </Button>
        <Button onClick={onAddDish} data-testid="visit-add-dish">
          <Icon name="plus" size={20} />
          {t('places.dish.add')}
        </Button>
      </div>
    </Card>
  )
}
