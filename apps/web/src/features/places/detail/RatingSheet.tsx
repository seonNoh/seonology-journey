import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { useVisitMutations } from '@/api/places'
import type { Visit } from '@/api/types'
import { Sheet } from '@/components/Sheet'
import { Button, Field, Textarea } from '@/components/ui'
import { Segmented } from '@/features/ledger/Segmented'
import { useServerForm } from '@/features/trips/useServerForm'
import { formatLongDate } from '@/lib/format'
import { StarsInput } from '../Stars'
import { usePlaceReport } from './usePlaceReport'

/** 다시 갈 뜻의 값과 문구 */
export const AGAIN = [
  { value: 1, key: 'yes' },
  { value: 0, key: 'soso' },
  { value: -1, key: 'no' },
] as const

/** 내 평가. 저장하면 통째로 바뀌므로 세 칸을 늘 함께 보낸다. 평가에는 버전이 없다 */
export function RatingSheet({
  placeId,
  visit,
  mySub,
  onClose,
}: {
  placeId: string
  visit: Visit
  mySub: string | undefined
  onClose: () => void
}) {
  const { t, i18n } = useTranslation()
  const report = usePlaceReport(placeId)
  const { rate } = useVisitMutations(placeId)
  const commentId = useId()
  const mine = visit.ratings.find((r) => r.user_sub === mySub)
  const { form, setForm, dirty } = useServerForm(true, {
    stars: mine?.stars ?? null,
    again: mine?.again ?? null,
    comment: mine?.comment ?? '',
  })
  const save = async () => {
    try {
      await rate.mutateAsync({
        id: visit.id,
        body: { ...form, comment: form.comment.trim() || null },
      })
      onClose()
    } catch (e) {
      report(e)
    }
  }
  return (
    <Sheet
      open
      title={t(mine ? 'places.visit.rateAgain' : 'places.visit.rate')}
      onClose={onClose}
      dirty={dirty}
      footer={
        <Button
          variant="primary"
          block
          disabled={!dirty || rate.isPending}
          onClick={() => void save()}
          data-testid="rating-save"
        >
          {t('common.save')}
        </Button>
      }
    >
      <div className="flex flex-col gap-5">
        <p className="text-sub text-muted">{formatLongDate(visit.visited_on, i18n.language)}</p>
        <StarsInput
          label={t('places.visit.stars')}
          value={form.stars}
          onChange={(stars) => setForm((f) => ({ ...f, stars }))}
        />
        <div className="flex flex-col gap-1">
          <p className="text-sub font-medium text-text-sub">{t('places.again.label')}</p>
          <Segmented
            label={t('places.again.label')}
            value={String(form.again)}
            options={AGAIN.map((a) => ({
              key: String(a.value),
              label: t(`places.again.${a.key}`),
            }))}
            // 고른 것을 다시 누르면 지운다. 별점과 같다
            onChange={(k) =>
              setForm((f) => ({ ...f, again: String(f.again) === k ? null : Number(k) }))
            }
            testId="again"
          />
        </div>
        <Field label={t('places.visit.comment')} htmlFor={commentId}>
          <Textarea
            id={commentId}
            rows={2}
            value={form.comment}
            onChange={(e) => setForm((f) => ({ ...f, comment: e.target.value }))}
            data-testid="rating-comment"
          />
        </Field>
      </div>
    </Sheet>
  )
}
