import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { documentTextOutline, openOutline } from 'ionicons/icons'
import { useCardMutations, useCardVouchers, useCards } from '@/api/hooks'
import type { CardCategory, CountryCode, PlanCard, Place, Trip, TripDay } from '@/api/types'
import { CATEGORIES } from '@/api/types'
import { Badge, Button, Field, Input, Select, Textarea, Toggle } from '@/components/ui'
import { Icon } from '@/components/Icon'
import { Sheet } from '@/components/Sheet'
import { useToast } from '@/components/Toast'
import { errorText, useErrorReporter } from '@/hooks/useErrorReporter'
import { defaultAlarmMinutes } from '@/lib/cardMeta'
import { formatDateTime } from '@/lib/format'
import { nextSortOrder } from '@/lib/planModel'
import { loadAlarmDefaults } from '@/features/settings/alarmDefaults'
import {
  applyDraft,
  buildCreate,
  buildPatch,
  DETAIL_FIELDS,
  emptyForm,
  formFromCard,
  validateForm,
  type CardForm,
  type FieldDef,
} from './cardForm'
import { isOdptCard } from '@/lib/cardMeta'
import { OdptNotice } from './OdptNotice'
import { PlaceSearchField } from './PlaceSearchField'
import { linkVoucher, parseVoucher } from './voucher'

interface Props {
  open: boolean
  onClose: () => void
  trip: Trip
  days: TripDay[]
  /** 편집할 카드. 없으면 새 카드 */
  card?: PlanCard | null
  /** 새 카드일 때의 시작 값 */
  newCategory?: CardCategory
  newDayId?: string
}

export function CardSheet({
  open,
  onClose,
  trip,
  days,
  card,
  newCategory = 'schedule',
  newDayId = '',
}: Props) {
  const { t } = useTranslation()
  const { notify } = useToast()
  const report = useErrorReporter()
  const cardsQuery = useCards(trip.id)
  const { create, patch, remove } = useCardMutations(trip.id)
  const voucherQuery = useCardVouchers(trip.id, card?.id)
  const tz = card?.timezone ?? trip.timezone

  const [form, setForm] = useState<CardForm>(() =>
    card
      ? formFromCard(card)
      : emptyForm(newCategory, { dayId: newDayId, alarmDefaults: loadAlarmDefaults() }),
  )
  const [baseVersion, setBaseVersion] = useState(card?.version ?? 0)
  // 저장이 409로 거절되어 이미 충돌을 알린 버전
  const reportedVersion = useRef<number | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState(false)
  const [voucherMediaId, setVoucherMediaId] = useState<string | null>(null)
  const [parsing, setParsing] = useState(false)
  const fileRef = useRef<HTMLInputElement>(null)

  // 열릴 때마다 처음 값으로 되돌린다
  const openKey = `${open}:${card?.id ?? 'new'}:${newCategory}:${newDayId}`
  const lastKey = useRef(openKey)
  useEffect(() => {
    if (lastKey.current === openKey) return
    lastKey.current = openKey
    if (!open) return
    setForm(
      card
        ? formFromCard(card)
        : emptyForm(newCategory, { dayId: newDayId, alarmDefaults: loadAlarmDefaults() }),
    )
    setBaseVersion(card?.version ?? 0)
    setError(null)
    setConfirmDelete(false)
    setVoucherMediaId(null)
  }, [openKey, open, card, newCategory, newDayId])

  // 다른 기기가 같은 카드를 바꾸면 최신 값으로 다시 채운다(설계서 7.3)
  const live = card ? cardsQuery.data?.find((c) => c.id === card.id) : undefined
  useEffect(() => {
    if (!open || !card || !cardsQuery.data) return
    if (!live) {
      notify(t('card.removedElsewhere'), 'error')
      onClose()
      return
    }
    if (live.version !== baseVersion) {
      setForm(formFromCard(live))
      setBaseVersion(live.version)
      if (reportedVersion.current !== baseVersion) notify(t('error.conflict.card'), 'error')
    }
  }, [live?.version, live === undefined]) // eslint-disable-line react-hooks/exhaustive-deps

  const set = <K extends keyof CardForm>(k: K, v: CardForm[K]) => setForm((f) => ({ ...f, [k]: v }))
  const setDetail = (k: string, v: string) =>
    setForm((f) => ({ ...f, details: { ...f.details, [k]: v } }))

  const country = (form.countryCode || trip.countries[0]) as CountryCode | undefined
  const sortOrder = useMemo(
    () => nextSortOrder(cardsQuery.data ?? [], form.dayId || null),
    [cardsQuery.data, form.dayId],
  )

  const changeCategory = (c: CardCategory) =>
    setForm((f) => ({
      ...f,
      category: c,
      status:
        c === 'visit_candidate' ? 'candidate' : f.status === 'candidate' ? 'planned' : f.status,
      dayId: c === 'visit_candidate' ? '' : f.dayId,
      details: {},
      kv: [],
      extra: {},
      alarmMinutes: (loadAlarmDefaults()[c] ?? defaultAlarmMinutes(c)).join(', '),
    }))

  const pickPlace = (p: Place) =>
    setForm((f) => ({
      ...f,
      placeName: p.name,
      placeNameLocal: p.name_local ?? f.placeNameLocal,
      address: p.address ?? f.address,
      geom: p.geom ?? f.geom,
      countryCode: p.country_code === 'OTHER' ? f.countryCode : p.country_code,
      externalProvider: p.provider,
      externalPlaceId: p.id,
      title: f.title || p.name,
    }))

  const onVoucherFile = async (file: File | undefined) => {
    if (!file) return
    setParsing(true)
    setError(null)
    try {
      const draft = await parseVoucher(trip.id, file)
      setForm((f) => applyDraft(f, draft, tz))
      setVoucherMediaId(draft.media_id)
      notify(t('voucher.filled'), 'ok')
    } catch (e) {
      setError(errorText(t, e))
    } finally {
      setParsing(false)
    }
  }

  const save = async () => {
    const problem = validateForm(form)
    if (problem) {
      setError(t(`card.error.${problem}`))
      return
    }
    setSaving(true)
    setError(null)
    try {
      const saved = card
        ? await patch.mutateAsync({ id: card.id, body: buildPatch(form, tz, baseVersion) })
        : await create.mutateAsync(buildCreate(form, tz, sortOrder))
      if (voucherMediaId) {
        try {
          await linkVoucher(trip.id, voucherMediaId, saved.id)
        } catch {
          notify(t('voucher.linkFailed'), 'error')
        }
      }
      notify(t(card ? 'card.saved' : 'card.created'), 'ok')
      onClose()
    } catch (e) {
      const kind = report(e, 'card')
      if (kind === 'conflict') reportedVersion.current = baseVersion
      else setError(errorText(t, e))
    } finally {
      setSaving(false)
    }
  }

  const doDelete = async () => {
    if (!card) return
    try {
      await remove.mutateAsync(card.id)
      notify(t('card.deleted'), 'ok')
      onClose()
    } catch (e) {
      report(e, 'card')
    }
  }

  const renderField = (def: FieldDef) => {
    const id = `d-${def.key}`
    const label = t(`card.field.${def.key}`)
    const value = form.details[def.key] ?? ''
    if (def.kind === 'select') {
      return (
        <Field key={def.key} label={label} htmlFor={id}>
          <Select
            id={id}
            value={value}
            onChange={(e) => setDetail(def.key, e.target.value)}
            data-testid={id}
          >
            <option value="">{t('common.unset')}</option>
            {def.options?.map((o) => (
              <option key={o} value={o}>
                {t(`card.enum.${def.key}.${o}`)}
              </option>
            ))}
          </Select>
        </Field>
      )
    }
    const mono =
      def.key === 'train_or_flight_no' ||
      def.key === 'dep_platform' ||
      def.key === 'arr_platform' ||
      def.kind === 'time' ||
      def.kind === 'number'
    return (
      <Field key={def.key} label={label} htmlFor={id}>
        <Input
          id={id}
          data-testid={id}
          type={
            def.kind === 'number'
              ? 'number'
              : def.kind === 'url'
                ? 'url'
                : def.kind === 'time'
                  ? 'time'
                  : 'text'
          }
          inputMode={def.kind === 'number' ? 'decimal' : undefined}
          value={value}
          onChange={(e) => setDetail(def.key, e.target.value)}
          className={mono ? 'font-mono' : ''}
        />
      </Field>
    )
  }

  const vouchers = voucherQuery.data ?? []
  const title = card
    ? t('card.editTitle')
    : t('card.newTitle', { category: t(`category.full.${form.category}`) })

  return (
    <Sheet
      open={open}
      onClose={onClose}
      title={title}
      footer={
        <>
          {card ? (
            confirmDelete ? (
              <Button variant="danger" onClick={doDelete} data-testid="card-delete-confirm">
                {t('card.deleteConfirm')}
              </Button>
            ) : (
              <Button
                variant="danger"
                onClick={() => setConfirmDelete(true)}
                data-testid="card-delete"
              >
                {t('common.delete')}
              </Button>
            )
          ) : null}
          <span className="flex-1" />
          <Button variant="subtle" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button variant="primary" onClick={save} disabled={saving} data-testid="card-save">
            {t('common.save')}
          </Button>
        </>
      }
    >
      <form
        className="flex flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          void save()
        }}
        data-testid="card-form"
      >
        {error ? (
          <p
            role="alert"
            data-testid="card-error"
            className="rounded-md border border-danger px-3 py-2 text-sub text-danger"
          >
            {error}
          </p>
        ) : null}

        {card && isOdptCard(card) ? <OdptNotice card={card} /> : null}

        {!card ? (
          <Field label={t('card.field.category')} htmlFor="f-category">
            <Select
              id="f-category"
              value={form.category}
              onChange={(e) => changeCategory(e.target.value as CardCategory)}
              data-testid="f-category"
            >
              {CATEGORIES.map((c) => (
                <option key={c} value={c}>
                  {t(`category.full.${c}`)}
                </option>
              ))}
            </Select>
          </Field>
        ) : null}

        <Field label={t('card.field.title')} htmlFor="f-title">
          <Input
            id="f-title"
            data-testid="f-title"
            value={form.title}
            onChange={(e) => set('title', e.target.value)}
            required
          />
        </Field>

        <div className="grid grid-cols-2 gap-3">
          <Field label={t('card.field.status')} htmlFor="f-status">
            <Select
              id="f-status"
              value={form.status}
              onChange={(e) => set('status', e.target.value as CardForm['status'])}
              data-testid="f-status"
            >
              {(['candidate', 'planned', 'confirmed', 'completed', 'skipped'] as const).map((s) => (
                <option key={s} value={s}>
                  {t(`card.enum.status.${s}`)}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={t('card.field.day')} htmlFor="f-day">
            <Select
              id="f-day"
              value={form.dayId}
              onChange={(e) => set('dayId', e.target.value)}
              data-testid="f-day"
            >
              <option value="">{t('plan.unassigned')}</option>
              {days.map((d) => (
                <option key={d.id} value={d.id}>
                  Day {d.day_number} · {d.travel_date.slice(5).replace('-', '.')}
                </option>
              ))}
            </Select>
          </Field>
        </div>

        <div className="grid gap-3 sm:grid-cols-2">
          <Field label={t('card.field.start')} htmlFor="f-start">
            <Input
              id="f-start"
              data-testid="f-start"
              type="datetime-local"
              className="font-mono"
              value={form.start}
              onChange={(e) => set('start', e.target.value)}
            />
          </Field>
          <Field label={t('card.field.end')} htmlFor="f-end">
            <Input
              id="f-end"
              data-testid="f-end"
              type="datetime-local"
              className="font-mono"
              value={form.end}
              onChange={(e) => set('end', e.target.value)}
            />
          </Field>
        </div>

        <fieldset className="flex flex-col gap-3 border-t border-line pt-4">
          <legend className="sr-only">{t('card.section.place')}</legend>
          <Field label={t('card.section.place')}>
            <PlaceSearchField country={country} onPick={pickPlace} />
          </Field>
          <div className="grid grid-cols-2 gap-3">
            <Field label={t('card.field.place_name')} htmlFor="f-place">
              <Input
                id="f-place"
                data-testid="f-place"
                value={form.placeName}
                onChange={(e) => set('placeName', e.target.value)}
              />
            </Field>
            <Field label={t('card.field.place_name_local')} htmlFor="f-place-local">
              <Input
                id="f-place-local"
                lang="ja"
                value={form.placeNameLocal}
                onChange={(e) => set('placeNameLocal', e.target.value)}
              />
            </Field>
          </div>
          <Field label={t('card.field.address')} htmlFor="f-address">
            <Input
              id="f-address"
              value={form.address}
              onChange={(e) => set('address', e.target.value)}
            />
          </Field>
          {form.geom ? (
            <p className="font-mono text-caption text-gray-80">
              {form.geom.lat.toFixed(5)}, {form.geom.lng.toFixed(5)}
            </p>
          ) : null}
        </fieldset>

        <fieldset className="grid gap-3 border-t border-line pt-4 sm:grid-cols-2">
          <legend className="sr-only">{t('card.section.details')}</legend>
          {DETAIL_FIELDS[form.category].map(renderField)}
        </fieldset>

        {form.category === 'etc' ? (
          <div className="flex flex-col gap-2">
            <span className="text-sub font-medium text-gray-80">{t('card.field.kv_items')}</span>
            {form.kv.map((row, i) => (
              <div key={i} className="grid grid-cols-[1fr_1fr_auto] gap-2">
                <Input
                  aria-label={t('card.kv.key')}
                  value={row.key}
                  onChange={(e) =>
                    set(
                      'kv',
                      form.kv.map((r, j) => (j === i ? { ...r, key: e.target.value } : r)),
                    )
                  }
                />
                <Input
                  aria-label={t('card.kv.value')}
                  value={row.value}
                  onChange={(e) =>
                    set(
                      'kv',
                      form.kv.map((r, j) => (j === i ? { ...r, value: e.target.value } : r)),
                    )
                  }
                />
                <Button
                  variant="subtle"
                  onClick={() =>
                    set(
                      'kv',
                      form.kv.filter((_, j) => j !== i),
                    )
                  }
                >
                  {t('common.delete')}
                </Button>
              </div>
            ))}
            <Button
              variant="subtle"
              size="sm"
              className="self-start"
              onClick={() => set('kv', [...form.kv, { key: '', value: '' }])}
            >
              {t('card.kv.add')}
            </Button>
          </div>
        ) : null}

        <div className="grid grid-cols-2 gap-3 border-t border-line pt-4">
          <Field label={t('card.field.booking_ref')} htmlFor="f-ref">
            <Input
              id="f-ref"
              data-testid="f-ref"
              className="font-mono"
              value={form.bookingRef}
              onChange={(e) => set('bookingRef', e.target.value)}
            />
          </Field>
          <Field label={t('card.field.cost')} htmlFor="f-cost">
            <div className="flex gap-2">
              <Input
                id="f-cost"
                type="number"
                inputMode="decimal"
                className="font-mono"
                value={form.costAmount}
                onChange={(e) => set('costAmount', e.target.value)}
              />
              <Select
                aria-label={t('expense.currency')}
                className="w-24"
                value={form.costCurrency}
                onChange={(e) => set('costCurrency', e.target.value)}
              >
                <option value="JPY">JPY</option>
                <option value="KRW">KRW</option>
              </Select>
            </div>
          </Field>
        </div>

        <Field label={t('card.field.notes')} htmlFor="f-notes">
          <Textarea
            id="f-notes"
            rows={3}
            value={form.notes}
            onChange={(e) => set('notes', e.target.value)}
          />
        </Field>

        <div className="flex flex-col gap-2 border-t border-line pt-4">
          <div className="flex items-center justify-between">
            <span className="text-sub font-medium text-gray-80">
              {t('card.field.calendar_sync_on')}
            </span>
            <Toggle
              checked={form.calendarSyncOn}
              onChange={(v) => set('calendarSyncOn', v)}
              label={t('card.field.calendar_sync_on')}
            />
          </div>
          {form.calendarSyncOn ? (
            <Field
              label={t('card.field.alarm_minutes')}
              htmlFor="f-alarm"
              hint={t('card.alarmHint')}
            >
              <Input
                id="f-alarm"
                className="font-mono"
                value={form.alarmMinutes}
                onChange={(e) => set('alarmMinutes', e.target.value)}
              />
            </Field>
          ) : null}
        </div>

        <div
          className="flex flex-col gap-2 border-t border-line pt-4"
          data-testid="voucher-section"
        >
          <div className="flex items-center justify-between">
            <span className="text-sub font-medium text-gray-80">{t('voucher.title')}</span>
            <Button
              variant="outline"
              size="sm"
              onClick={() => fileRef.current?.click()}
              disabled={parsing}
              data-testid="voucher-pick"
            >
              {parsing ? t('voucher.parsing') : t('voucher.upload')}
            </Button>
            <input
              ref={fileRef}
              type="file"
              accept="image/*,application/pdf"
              className="hidden"
              data-testid="voucher-input"
              onChange={(e) => {
                void onVoucherFile(e.target.files?.[0])
                e.target.value = ''
              }}
            />
          </div>
          {voucherMediaId ? <Badge tone="primary">{t('voucher.attachedOnSave')}</Badge> : null}
          {vouchers.length > 0 ? (
            <ul className="flex flex-col gap-1">
              {vouchers.map((v) => (
                <li key={v.id}>
                  <a
                    href={v.original_url ?? v.thumb_lg_url}
                    target="_blank"
                    rel="noreferrer"
                    className="flex min-h-10 items-center gap-2 rounded-md border border-line px-3 text-sub text-primary hover:bg-gray-05"
                  >
                    <Icon src={documentTextOutline} className="text-[20px]" />
                    <span className="flex-1">{t('voucher.original')}</span>
                    <span className="font-mono text-caption text-gray-80">
                      {formatDateTime(v.created_at, tz)}
                    </span>
                    <Icon src={openOutline} className="text-[18px]" />
                  </a>
                </li>
              ))}
            </ul>
          ) : null}
        </div>
      </form>
    </Sheet>
  )
}
