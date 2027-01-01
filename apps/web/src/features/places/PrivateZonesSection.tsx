import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { usePrivateZoneMutations, usePrivateZones } from '@/api/places'
import { qk } from '@/api/keys'
import type { Coordinates, PrivateZone } from '@/api/types'
import { uuid7 } from '@/api/uuid7'
import { Card } from '@/components/Card'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { Icon } from '@/components/Icon'
import { ListRow } from '@/components/ListRow'
import { useToast } from '@/components/Toast'
import { Button, ErrorNotice, Field, Input, Select, Skeleton } from '@/components/ui'
import { useErrorReporter } from '@/hooks/useErrorReporter'
import { formatDistance } from '@/lib/format'
import { parseLatLng } from './TimelineImport/geo'

/** 서버가 받는 범위는 50~2000m이다 */
const RADII = [100, 200, 300, 500, 1000, 2000] as const
const DEFAULT_RADIUS = 200

type GeoProblem = 'denied' | 'unavailable'

/** 지금 위치를 한 번만 읽는다 */
const readHere = () =>
  new Promise<Coordinates & { accuracy: number }>((resolve, reject) => {
    if (!('geolocation' in navigator)) return reject('unavailable' satisfies GeoProblem)
    navigator.geolocation.getCurrentPosition(
      ({ coords }) =>
        resolve({ lat: coords.latitude, lng: coords.longitude, accuracy: coords.accuracy }),
      (e) =>
        reject((e.code === e.PERMISSION_DENIED ? 'denied' : 'unavailable') satisfies GeoProblem),
      { enableHighAccuracy: true, maximumAge: 0, timeout: 20_000 },
    )
  })

/** 좌표는 입력 칸에만 있고 읽은 위치는 글자로 보이지 않는다. 지도를 열면 집 위치가 지도 서버로 나가므로 지도에서 고르지 않는다 */
function ZoneForm({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation()
  const { notify } = useToast()
  const report = useErrorReporter()
  const { create } = usePrivateZoneMutations()
  // 저장에 실패해 다시 눌러도 구역이 둘로 늘지 않게 한다
  const [id] = useState(uuid7)
  const [label, setLabel] = useState('')
  const [radius, setRadius] = useState<number>(DEFAULT_RADIUS)
  const [typed, setTyped] = useState('')
  const [here, setHere] = useState<(Coordinates & { accuracy: number }) | null>(null)
  const [locating, setLocating] = useState(false)
  const [problem, setProblem] = useState<GeoProblem | null>(null)

  const point = here ?? parseLatLng(typed)
  const invalid = !here && typed.trim() !== '' && !point
  const ready = label.trim() !== '' && point !== null

  const locate = async () => {
    setLocating(true)
    setProblem(null)
    try {
      setHere(await readHere())
      setTyped('')
    } catch (e) {
      setProblem(e as GeoProblem)
    } finally {
      setLocating(false)
    }
  }

  const save = (e: FormEvent) => {
    e.preventDefault()
    if (!point || !ready || create.isPending) return
    create.mutate(
      {
        id,
        label: label.trim(),
        geom: { lat: point.lat, lng: point.lng },
        radius_m: radius,
      },
      {
        onSuccess: () => {
          notify(t('zones.added'), 'ok')
          onClose()
        },
        onError: (err) => report(err, 'settings', [qk.privateZones]),
      },
    )
  }

  return (
    <form onSubmit={save} autoComplete="off" data-testid="zone-form">
      <Card className="flex flex-col gap-4">
        <Field label={t('zones.label')} htmlFor="zone-label">
          <Input
            id="zone-label"
            value={label}
            maxLength={50}
            placeholder={t('zones.labelHint')}
            onChange={(e) => setLabel(e.target.value)}
            data-testid="zone-label"
          />
        </Field>
        <Field label={t('zones.point')} htmlFor="zone-point" hint={t('zones.pointHint')}>
          <Input
            id="zone-point"
            value={typed}
            inputMode="text"
            autoComplete="off"
            spellCheck={false}
            aria-invalid={invalid}
            placeholder={t('zones.pointExample')}
            onChange={(e) => {
              setTyped(e.target.value)
              setHere(null)
            }}
            data-testid="zone-point"
          />
        </Field>
        <div className="flex flex-wrap items-center gap-3">
          <Button onClick={() => void locate()} disabled={locating} data-testid="zone-here">
            <Icon name="locate-fixed" size={20} />
            {t(locating ? 'zones.locating' : 'zones.here')}
          </Button>
          <p className="text-sub text-muted" role="status" data-testid="zone-located">
            {here ? t('zones.located', { accuracy: formatDistance(here.accuracy) }) : null}
          </p>
        </div>
        {here && here.accuracy > radius ? (
          <p className="text-sub" data-testid="zone-inaccurate">
            {t('zones.inaccurate')}
          </p>
        ) : null}
        {invalid || problem ? (
          <p role="alert" className="text-sub text-error">
            {t(problem ? `zones.geo.${problem}` : 'zones.invalid')}
          </p>
        ) : null}
        <Field label={t('zones.radius')} htmlFor="zone-radius">
          <Select
            id="zone-radius"
            value={radius}
            onChange={(e) => setRadius(Number(e.target.value))}
            data-testid="zone-radius"
          >
            {RADII.map((m) => (
              <option key={m} value={m}>
                {formatDistance(m)}
              </option>
            ))}
          </Select>
        </Field>
        <div className="flex flex-wrap gap-2">
          <Button
            type="submit"
            variant="primary"
            disabled={!ready || create.isPending}
            data-testid="zone-save"
          >
            {t('common.save')}
          </Button>
          <Button onClick={onClose}>{t('common.cancel')}</Button>
        </div>
      </Card>
    </form>
  )
}

/** 기록 제외 구역. 주소는 `/settings#sec-zones`이다 */
export function PrivateZonesSection() {
  const { t } = useTranslation()
  const { notify } = useToast()
  const report = useErrorReporter()
  const zones = usePrivateZones()
  const { remove } = usePrivateZoneMutations()
  const [adding, setAdding] = useState(false)
  const [asking, setAsking] = useState<PrivateZone | null>(null)

  return (
    <section
      id="sec-zones"
      aria-labelledby="sec-zones-title"
      className="flex scroll-mt-[calc(var(--bar-h)+var(--safe-top))] flex-col gap-3 border-t border-line pt-6"
      data-testid="zones-section"
    >
      <h2 id="sec-zones-title" className="text-title">
        {t('zones.title')}
      </h2>
      <p className="text-body text-muted">{t('zones.body')}</p>

      {zones.isError && !zones.data ? (
        <ErrorNotice
          text={t('common.error')}
          onRetry={() => void zones.refetch()}
          retryLabel={t('common.retry')}
        />
      ) : !zones.data ? (
        <Skeleton className="h-12" />
      ) : zones.data.length === 0 ? (
        <p className="text-sub text-muted" data-testid="zones-empty">
          {t('zones.empty')}
        </p>
      ) : (
        <Card padded={false}>
          <ul className="divide-y divide-line">
            {zones.data.map((z) => (
              <li key={z.id}>
                <ListRow
                  icon="shield"
                  title={z.label}
                  subtitle={t('zones.within', { radius: formatDistance(z.radius_m) })}
                  trailing={
                    <Button
                      variant="ghost"
                      disabled={remove.isPending}
                      aria-label={t('zones.remove', { name: z.label })}
                      onClick={() => setAsking(z)}
                      data-testid="zone-remove"
                    >
                      <Icon name="trash-2" size={20} />
                    </Button>
                  }
                  testId="zone-row"
                />
              </li>
            ))}
          </ul>
        </Card>
      )}

      {adding ? (
        <ZoneForm onClose={() => setAdding(false)} />
      ) : (
        <Button className="self-start" onClick={() => setAdding(true)} data-testid="zone-add">
          <Icon name="plus" size={20} />
          {t('zones.add')}
        </Button>
      )}

      <ConfirmDialog
        open={asking !== null}
        tone="danger"
        title={t('zones.removeTitle', { name: asking?.label ?? '' })}
        message={t('zones.removeBody')}
        confirmLabel={t('common.delete')}
        cancelLabel={t('common.cancel')}
        onCancel={() => setAsking(null)}
        onConfirm={() => {
          if (!asking) return
          remove.mutate(asking.id, {
            onSuccess: () => notify(t('zones.removed'), 'ok'),
            onError: (e) => report(e, 'settings', [qk.privateZones]),
          })
          setAsking(null)
        }}
      />
    </section>
  )
}
