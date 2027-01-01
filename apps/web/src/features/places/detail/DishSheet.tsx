import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useVisitMutations } from '@/api/places'
import type { Money, SavedPlace, Visit, VisitDish } from '@/api/types'
import { uuid7 } from '@/api/uuid7'
import { MoneyInput } from '@/components/MoneyInput'
import { Sheet } from '@/components/Sheet'
import { Button, Field, Input, Textarea } from '@/components/ui'
import { useServerForm } from '@/features/trips/useServerForm'
import { formatLongDate } from '@/lib/format'
import { usePlaceReport } from './usePlaceReport'

const CURRENCIES = ['JPY', 'KRW'] as const

/** 메뉴 추가와 수정. 가격은 추가할 때만 적는다(수정 API에 없음) */
export function DishSheet({
  place,
  visit,
  dish,
  onClose,
}: {
  place: SavedPlace
  visit: Visit
  /** 없으면 추가한다 */
  dish?: VisitDish
  onClose: () => void
}) {
  const { t, i18n } = useTranslation()
  const report = usePlaceReport(place.id)
  const { addDish, patchDish } = useVisitMutations(place.id)
  const fieldId = useId()
  const [id] = useState(uuid7)
  const [price, setPrice] = useState<Money | null>(null)
  const [currency, setCurrency] = useState<string>(place.country_code === 'KR' ? 'KRW' : 'JPY')
  const { form, setForm, dirty } = useServerForm(true, {
    name: dish?.name ?? '',
    comment: dish?.comment ?? '',
  })
  const name = form.name.trim()
  const busy = addDish.isPending || patchDish.isPending

  const save = async () => {
    try {
      if (dish)
        await patchDish.mutateAsync({
          id: dish.id,
          body: { version: dish.version, name, comment: form.comment.trim() || null },
        })
      else await addDish.mutateAsync({ id: visit.id, body: { id, name, price } })
      onClose()
    } catch (e) {
      report(e)
    }
  }
  return (
    <Sheet
      open
      title={t(dish ? 'places.dish.edit' : 'places.dish.add')}
      onClose={onClose}
      dirty={dirty || price !== null}
      footer={
        <Button
          variant="primary"
          block
          disabled={!name || busy}
          onClick={() => void save()}
          data-testid="dish-save"
        >
          {t('common.save')}
        </Button>
      }
    >
      <div className="flex flex-col gap-5">
        <p className="text-sub text-muted">{formatLongDate(visit.visited_on, i18n.language)}</p>
        <Field label={t('places.dish.name')} htmlFor={`${fieldId}-name`}>
          <Input
            id={`${fieldId}-name`}
            value={form.name}
            onChange={(e) => setForm((f) => ({ ...f, name: e.target.value }))}
            data-testid="dish-name"
          />
        </Field>
        {dish ? (
          <Field label={t('places.dish.comment')} htmlFor={`${fieldId}-comment`}>
            <Textarea
              id={`${fieldId}-comment`}
              rows={2}
              value={form.comment}
              onChange={(e) => setForm((f) => ({ ...f, comment: e.target.value }))}
              data-testid="dish-comment"
            />
          </Field>
        ) : (
          <MoneyInput
            label={t('places.dish.price')}
            value={price}
            currency={currency}
            onChange={setPrice}
            currencies={CURRENCIES}
            onCurrencyChange={setCurrency}
            testId="dish-price"
          />
        )}
      </div>
    </Sheet>
  )
}
