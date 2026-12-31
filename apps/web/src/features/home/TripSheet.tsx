import { useState } from 'react'
import { useNavigate } from 'react-router'
import { useTranslation } from 'react-i18next'
import { useTripMutations } from '@/api/hooks'
import type { Trip, TripCreateRequest } from '@/api/types'
import { Button, Field, Input, Pill, Select } from '@/components/ui'
import { isValidTimeZone } from '@/lib/format'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { Sheet } from '@/components/Sheet'
import { useToast } from '@/components/Toast'
import { forgetDeletedTrip, rememberDeletedTrip } from '@/app/deletedTrips'
import { useServerForm } from '@/features/trips/useServerForm'
import { errorText, useErrorReporter } from '@/hooks/useErrorReporter'

interface Props {
  open: boolean
  onClose: () => void
  /** 없으면 새 여정 */
  trip?: Trip
}

interface FormState {
  title: string
  start: string
  end: string
  countries: string[]
  regions: string
  timezone: string
  status: Trip['status']
  budgetKrw: string
  budgetJpy: string
}

const tzFor = (countries: string[], current: string) => {
  if (countries.includes('JP')) return 'Asia/Tokyo'
  if (countries.includes('KR')) return 'Asia/Seoul'
  // 일본·한국이 아닌 여정은 사용자가 시간대를 직접 정한다
  return current
}

const isKnownTz = (tz: string) => tz === 'Asia/Tokyo' || tz === 'Asia/Seoul'

function initial(trip?: Trip): FormState {
  return trip
    ? {
        title: trip.title,
        start: trip.start_date,
        end: trip.end_date,
        countries: trip.countries,
        regions: trip.regions.join(', '),
        timezone: trip.timezone,
        status: trip.status,
        budgetKrw: trip.budget_krw != null ? String(trip.budget_krw) : '',
        budgetJpy: trip.budget_jpy != null ? String(trip.budget_jpy) : '',
      }
    : {
        title: '',
        start: '',
        end: '',
        countries: ['JP'],
        regions: '',
        timezone: 'Asia/Tokyo',
        status: 'planning',
        budgetKrw: '',
        budgetJpy: '',
      }
}

/** 새 여행 만들기, 수정, 삭제. 일차는 시작일부터 종료일까지 서버가 만든다 */
export function TripSheet({ open, onClose, trip }: Props) {
  const { t } = useTranslation()
  const nav = useNavigate()
  const { notify } = useToast()
  const report = useErrorReporter()
  const { create, patch, remove, restore } = useTripMutations()
  const { form: f, setForm: setF, dirty } = useServerForm(open, initial(trip))
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [confirming, setConfirming] = useState(false)

  const [wasOpen, setWasOpen] = useState(open)
  if (wasOpen !== open) {
    setWasOpen(open)
    setError(null)
    setConfirming(false)
  }

  const toggleCountry = (c: string) =>
    setF((s) => {
      const countries = s.countries.includes(c)
        ? s.countries.filter((x) => x !== c)
        : [...s.countries, c]
      return { ...s, countries, timezone: tzFor(countries, s.timezone) }
    })

  const submit = async () => {
    if (!f.title.trim()) return setError(t('trip.error.title'))
    if (!f.start || !f.end || f.end < f.start) return setError(t('trip.error.dates'))
    if (!isValidTimeZone(f.timezone)) return setError(t('trip.error.timezone'))
    const base: TripCreateRequest = {
      title: f.title.trim(),
      start_date: f.start,
      end_date: f.end,
      countries: f.countries,
      regions: f.regions
        .split(',')
        .map((r) => r.trim())
        .filter(Boolean),
      timezone: f.timezone,
      budget_krw: f.budgetKrw ? Number(f.budgetKrw) : null,
      budget_jpy: f.budgetJpy ? Number(f.budgetJpy) : null,
    }
    setBusy(true)
    setError(null)
    try {
      if (trip) {
        await patch.mutateAsync({
          id: trip.id,
          body: { version: trip.version, ...base, status: f.status },
        })
        notify(t('trip.saved'), 'ok')
        onClose()
      } else {
        const created = await create.mutateAsync(base)
        notify(t('trip.created'), 'ok')
        onClose()
        nav(`/trips/${created.trip.id}`)
      }
    } catch (e) {
      if (report(e, 'trip') === 'error') setError(errorText(t, e))
    } finally {
      setBusy(false)
    }
  }

  const undoDelete = async (id: string) => {
    try {
      await restore.mutateAsync(id)
      forgetDeletedTrip(id)
      notify(t('trip.restored'), 'ok')
    } catch (e) {
      report(e, 'trip')
    }
  }

  const doDelete = async () => {
    if (!trip) return
    setConfirming(false)
    setBusy(true)
    try {
      await remove.mutateAsync(trip.id)
      rememberDeletedTrip(trip)
      onClose()
      nav('/trips')
      notify(t('trip.deleted'), 'ok', {
        action: { label: t('common.undo'), onAction: () => void undoDelete(trip.id) },
      })
    } catch (e) {
      report(e, 'trip')
    } finally {
      setBusy(false)
    }
  }

  return (
    <Sheet
      open={open}
      onClose={onClose}
      dirty={dirty}
      title={trip ? t('trip.editTitle') : t('trip.newTitle')}
      footer={
        <>
          {trip ? (
            <Button
              variant="danger"
              onClick={() => setConfirming(true)}
              disabled={busy}
              data-testid="trip-delete"
            >
              {t('common.delete')}
            </Button>
          ) : null}
          <span className="flex-1" />
          <Button onClick={onClose}>{t('common.cancel')}</Button>
          <Button variant="primary" onClick={submit} disabled={busy} data-testid="trip-save">
            {trip ? t('common.save') : t('trip.create')}
          </Button>
        </>
      }
    >
      <form
        className="flex flex-col gap-4"
        data-testid="trip-form"
        onSubmit={(e) => {
          e.preventDefault()
          void submit()
        }}
      >
        {error ? (
          <p
            role="alert"
            className="rounded-input border border-error px-3 py-2 text-sub text-error"
            data-testid="trip-error"
          >
            {error}
          </p>
        ) : null}
        <Field label={t('trip.field.title')} htmlFor="t-title">
          <Input
            id="t-title"
            data-testid="t-title"
            value={f.title}
            onChange={(e) => setF({ ...f, title: e.target.value })}
            required
          />
        </Field>
        <div className="grid grid-cols-2 gap-3">
          <Field label={t('trip.field.start')} htmlFor="t-start">
            <Input
              id="t-start"
              data-testid="t-start"
              type="date"
              className="font-mono"
              value={f.start}
              onChange={(e) => setF({ ...f, start: e.target.value })}
            />
          </Field>
          <Field label={t('trip.field.end')} htmlFor="t-end">
            <Input
              id="t-end"
              data-testid="t-end"
              type="date"
              className="font-mono"
              value={f.end}
              onChange={(e) => setF({ ...f, end: e.target.value })}
            />
          </Field>
        </div>
        <Field label={t('trip.field.countries')}>
          <div className="flex gap-2" role="group">
            {(['JP', 'KR', 'OTHER'] as const).map((c) => (
              <Pill
                key={c}
                active={f.countries.includes(c)}
                onClick={() => toggleCountry(c)}
                data-testid={`t-country-${c}`}
              >
                {t(`country.${c}`)}
              </Pill>
            ))}
          </div>
        </Field>
        <Field
          label={t('trip.field.regions')}
          htmlFor="t-regions"
          hint={t('trip.field.regionsHint')}
        >
          <Input
            id="t-regions"
            value={f.regions}
            onChange={(e) => setF({ ...f, regions: e.target.value })}
          />
        </Field>
        <div className="grid grid-cols-2 gap-3">
          <Field
            label={t('trip.field.timezone')}
            htmlFor="t-tz"
            hint={
              f.countries.includes('JP') || f.countries.includes('KR')
                ? undefined
                : t('trip.field.timezoneHint')
            }
          >
            {f.countries.includes('JP') || f.countries.includes('KR') ? (
              <Select
                id="t-tz"
                value={f.timezone}
                onChange={(e) => setF({ ...f, timezone: e.target.value })}
              >
                <option value="Asia/Tokyo">Asia/Tokyo</option>
                <option value="Asia/Seoul">Asia/Seoul</option>
                {!isKnownTz(f.timezone) ? <option value={f.timezone}>{f.timezone}</option> : null}
              </Select>
            ) : (
              <Input
                id="t-tz"
                data-testid="t-tz"
                className="font-mono"
                value={f.timezone}
                onChange={(e) => setF({ ...f, timezone: e.target.value.trim() })}
              />
            )}
          </Field>
          {trip ? (
            <Field label={t('trip.field.status')} htmlFor="t-status">
              <Select
                id="t-status"
                data-testid="t-status"
                value={f.status}
                onChange={(e) => setF({ ...f, status: e.target.value as Trip['status'] })}
              >
                {(['planning', 'ongoing', 'completed'] as const).map((s) => (
                  <option key={s} value={s}>
                    {t(`trip.status.${s}`)}
                  </option>
                ))}
              </Select>
            </Field>
          ) : null}
        </div>
        <div className="grid grid-cols-2 gap-3">
          <Field label={t('trip.field.budgetJpy')} htmlFor="t-bj">
            <Input
              id="t-bj"
              type="number"
              inputMode="numeric"
              className="font-mono"
              value={f.budgetJpy}
              onChange={(e) => setF({ ...f, budgetJpy: e.target.value })}
            />
          </Field>
          <Field label={t('trip.field.budgetKrw')} htmlFor="t-bk">
            <Input
              id="t-bk"
              type="number"
              inputMode="numeric"
              className="font-mono"
              value={f.budgetKrw}
              onChange={(e) => setF({ ...f, budgetKrw: e.target.value })}
            />
          </Field>
        </div>
      </form>
      <ConfirmDialog
        open={confirming}
        tone="danger"
        title={t('trip.deleteTitle')}
        message={t('trip.deleteBody')}
        confirmLabel={t('trip.delete')}
        cancelLabel={t('common.cancel')}
        onCancel={() => setConfirming(false)}
        onConfirm={() => void doDelete()}
      />
    </Sheet>
  )
}
