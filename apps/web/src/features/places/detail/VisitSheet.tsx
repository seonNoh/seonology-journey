import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useVisitMutations } from '@/api/places'
import type { SavedPlace, Visit } from '@/api/types'
import { uuid7 } from '@/api/uuid7'
import { Chip } from '@/components/Chip'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { Sheet } from '@/components/Sheet'
import { useToast } from '@/components/Toast'
import { Button, Field, Input, Textarea } from '@/components/ui'
import { useServerForm } from '@/features/trips/useServerForm'
import { isoToZonedLocal, zonedLocalToIso } from '@/lib/format'
import { movedLeftAt, placeTimeZone } from './text'
import type { People } from './usePeople'
import { usePlaceReport } from './usePlaceReport'

/** 방문 기록과 수정. 시각은 장소가 있는 곳의 시간으로 적는다 */
export function VisitSheet({
  place,
  visit,
  people,
  onClose,
  onCreated,
}: {
  place: SavedPlace
  /** 없으면 새로 기록한다 */
  visit?: Visit
  people: People
  onClose: () => void
  onCreated: (visit: Visit) => void
}) {
  const { t } = useTranslation()
  const { notify } = useToast()
  const report = usePlaceReport(place.id)
  const { create, patch, remove } = useVisitMutations(place.id)
  const fieldId = useId()
  // 같은 기록을 다시 보내도 방문이 둘이 되지 않게 한다
  const [id] = useState(uuid7)
  const [now] = useState(() => new Date().toISOString())
  const [asking, setAsking] = useState(false)
  const tz = visit?.timezone ?? placeTimeZone(place)
  const arrived = visit?.arrived_at ?? now
  const { form, setForm, dirty } = useServerForm(true, {
    at: isoToZonedLocal(arrived, tz),
    visitors: [...(visit?.visitors ?? people.subs)].sort(),
    note: visit?.note ?? '',
  })
  // 분 단위 입력이므로 고치지 않은 시각은 초까지 그대로 보낸다
  const iso =
    form.at === isoToZonedLocal(arrived, tz)
      ? new Date(arrived).toISOString()
      : zonedLocalToIso(form.at, tz)
  const busy = create.isPending || patch.isPending || remove.isPending
  const ready = !!iso && form.visitors.length > 0 && !busy

  const save = async () => {
    if (!iso) return
    const body = { arrived_at: iso, visitors: form.visitors, note: form.note.trim() || null }
    try {
      if (visit) {
        await patch.mutateAsync({
          id: visit.id,
          body: { ...body, version: visit.version, left_at: movedLeftAt(visit, iso) },
        })
        onClose()
      } else {
        const made = await create.mutateAsync({
          ...body,
          id,
          place_id: place.id,
          source: 'manual',
          state: 'confirmed',
          timezone: tz,
        })
        notify(t(made.id === id ? 'places.visit.saved' : 'places.visit.merged'), 'ok')
        onCreated(made)
      }
    } catch (e) {
      report(e)
    }
  }
  const del = async () => {
    setAsking(false)
    try {
      await remove.mutateAsync(visit!.id)
      onClose()
    } catch (e) {
      report(e)
    }
  }
  const toggle = (sub: string) =>
    setForm((f) => ({
      ...f,
      visitors: f.visitors.includes(sub)
        ? f.visitors.filter((s) => s !== sub)
        : [...f.visitors, sub].sort(),
    }))

  return (
    <Sheet
      open
      title={t(visit ? 'places.visit.edit' : 'places.visit.add')}
      onClose={onClose}
      dirty={dirty}
      footer={
        <>
          {visit ? (
            <Button
              variant="danger"
              disabled={busy}
              onClick={() => setAsking(true)}
              data-testid="visit-delete"
            >
              {t('common.delete')}
            </Button>
          ) : null}
          <Button
            variant="primary"
            block
            disabled={!ready}
            onClick={() => void save()}
            data-testid="visit-save"
          >
            {t('common.save')}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-5">
        <Field
          label={t('places.visit.at')}
          htmlFor={`${fieldId}-at`}
          hint={t('places.visit.atHint', { tz })}
        >
          <Input
            id={`${fieldId}-at`}
            type="datetime-local"
            value={form.at}
            onChange={(e) => setForm((f) => ({ ...f, at: e.target.value }))}
            data-testid="visit-at"
          />
        </Field>
        <fieldset className="flex flex-col gap-1">
          <legend className="text-sub font-medium text-text-sub">
            {t('places.visit.visitors')}
          </legend>
          <div className="flex flex-wrap gap-2">
            {people.subs.map((sub) => (
              <Chip
                key={sub}
                selected={form.visitors.includes(sub)}
                onClick={() => toggle(sub)}
                data-testid={`visitor-${sub === people.mySub ? 'me' : 'partner'}`}
              >
                {people.nameOf(sub)}
              </Chip>
            ))}
          </div>
          {form.visitors.length === 0 ? (
            <p role="alert" className="text-caption text-error">
              {t('places.visit.needVisitor')}
            </p>
          ) : null}
        </fieldset>
        <Field label={t('places.visit.note')} htmlFor={`${fieldId}-note`}>
          <Textarea
            id={`${fieldId}-note`}
            rows={3}
            value={form.note}
            onChange={(e) => setForm((f) => ({ ...f, note: e.target.value }))}
            data-testid="visit-note"
          />
        </Field>
      </div>
      <ConfirmDialog
        open={asking}
        tone="danger"
        title={t('places.visit.remove')}
        message={t('places.visit.removeBody')}
        confirmLabel={t('common.delete')}
        cancelLabel={t('common.cancel')}
        onCancel={() => setAsking(false)}
        onConfirm={() => void del()}
      />
    </Sheet>
  )
}
