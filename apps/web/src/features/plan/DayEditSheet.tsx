import { useTranslation } from 'react-i18next'
import { useDayPatch } from '@/api/hooks'
import type { TripDay } from '@/api/types'
import { Button, Field, Input, Textarea } from '@/components/ui'
import { Sheet } from '@/components/Sheet'
import { useToast } from '@/components/Toast'
import { useServerForm } from '@/features/trips/useServerForm'
import { useErrorReporter } from '@/hooks/useErrorReporter'

/** 일차 지역 라벨·하루 메모 수정 */
export function DayEditSheet({
  open,
  onClose,
  tripId,
  day,
}: {
  open: boolean
  onClose: () => void
  tripId: string
  day: TripDay | undefined
}) {
  const { t } = useTranslation()
  const { notify } = useToast()
  const report = useErrorReporter()
  const patch = useDayPatch(tripId)
  const { form, setForm, dirty } = useServerForm(open, {
    label: day?.region_label ?? '',
    note: day?.daily_note ?? '',
  })

  if (!day) return null
  const save = async () => {
    try {
      await patch.mutateAsync({
        dayId: day.id,
        body: {
          version: day.version,
          region_label: form.label.trim() || null,
          daily_note: form.note.trim() || null,
        },
      })
      notify(t('day.saved'), 'ok')
      onClose()
    } catch (e) {
      report(e, 'day')
    }
  }
  return (
    <Sheet
      open={open}
      onClose={onClose}
      dirty={dirty}
      title={`Day ${day.day_number} · ${day.travel_date}`}
      footer={
        <>
          <span className="flex-1" />
          <Button onClick={onClose}>{t('common.cancel')}</Button>
          <Button variant="primary" onClick={save} data-testid="day-save">
            {t('common.save')}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <Field label={t('day.region')} htmlFor="day-region">
          <Input
            id="day-region"
            data-testid="day-region"
            value={form.label}
            onChange={(e) => setForm({ ...form, label: e.target.value })}
          />
        </Field>
        <Field label={t('day.note')} htmlFor="day-note">
          <Textarea
            id="day-note"
            rows={4}
            value={form.note}
            onChange={(e) => setForm({ ...form, note: e.target.value })}
          />
        </Field>
      </div>
    </Sheet>
  )
}
