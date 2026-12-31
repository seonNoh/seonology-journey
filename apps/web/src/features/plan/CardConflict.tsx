import { useTranslation } from 'react-i18next'
import type { TripDay } from '@/api/types'
import { Icon } from '@/components/Icon'
import { Button } from '@/components/ui'
import { DETAIL_FIELDS } from './cardForm'
import type { FieldConflict } from './useCardDraft'

/** 양식의 칸 이름을 `card.field`의 문구 키로 */
const FIELD_LABEL: Record<string, string> = {
  title: 'title',
  status: 'status',
  dayId: 'day',
  start: 'start',
  end: 'end',
  placeName: 'place_name',
  placeNameLocal: 'place_name_local',
  address: 'address',
  costAmount: 'cost',
  costCurrency: 'cost',
  bookingRef: 'booking_ref',
  notes: 'notes',
  calendarSyncOn: 'calendar_sync_on',
  alarmMinutes: 'alarm_minutes',
  kv: 'kv_items',
}

const SELECT_KEYS = new Set(
  Object.values(DETAIL_FIELDS)
    .flat()
    .filter((f) => f.kind === 'select')
    .map((f) => f.key),
)

/** 다른 기기가 같은 카드를 고쳤을 때의 안내. 입력한 내용은 사용자가 고를 때만 바뀐다 */
export function CardConflict({
  conflicts,
  days,
  onKeep,
  onUseLatest,
}: {
  conflicts: FieldConflict[]
  days: TripDay[]
  onKeep: () => void
  onUseLatest: () => void
}) {
  const { t } = useTranslation()

  const nameOf = (path: string) => {
    const key = path.startsWith('details.') ? path.slice('details.'.length) : FIELD_LABEL[path]
    return key ? t(`card.field.${key}`) : undefined
  }
  const text = (path: string, v: unknown): string => {
    if (v === undefined || v === null || v === '') return t('common.unset')
    if (path === 'status') return t(`card.enum.status.${String(v)}`)
    if (path === 'dayId') {
      const d = days.find((x) => x.id === v)
      return d ? `Day ${d.day_number}` : t('plan.unassigned')
    }
    if (path === 'start' || path === 'end') return String(v).replace('T', ' ')
    if (typeof v === 'boolean') return v ? 'ON' : 'OFF'
    if (Array.isArray(v))
      return (v as { key: string; value: string }[]).map((r) => `${r.key}: ${r.value}`).join(', ')
    const key = path.slice('details.'.length)
    return path.startsWith('details.') && SELECT_KEYS.has(key)
      ? t(`card.enum.${key}.${String(v)}`)
      : String(v)
  }
  const rows = conflicts.flatMap((c) => {
    const name = nameOf(c.path)
    return name ? [{ ...c, name }] : []
  })

  return (
    <div
      role="alert"
      data-testid="card-conflict"
      className="flex flex-col gap-3 rounded-button border border-line-strong bg-bg-weak p-4"
    >
      <p className="flex items-start gap-2 text-sub">
        <Icon name="triangle-alert" size={20} className="text-warning" />
        {conflicts.length > 0 ? t('card.conflict.both') : t('card.conflict.kept')}
      </p>
      {rows.length > 0 ? (
        <ul className="flex flex-col gap-2">
          {rows.map((c) => (
            <li key={c.path} data-testid="card-conflict-field">
              <p className="text-caption text-muted">{c.name}</p>
              <dl className="grid grid-cols-2 gap-3 text-sub">
                <div className="min-w-0">
                  <dt className="text-caption text-muted">{t('card.conflict.mine')}</dt>
                  <dd className="break-words font-semibold">{text(c.path, c.mine)}</dd>
                </div>
                <div className="min-w-0">
                  <dt className="text-caption text-muted">{t('card.conflict.theirs')}</dt>
                  <dd className="break-words font-semibold">{text(c.path, c.theirs)}</dd>
                </div>
              </dl>
            </li>
          ))}
        </ul>
      ) : null}
      <div className="flex flex-wrap gap-2">
        <Button size="sm" variant="outline" onClick={onKeep} data-testid="card-conflict-keep">
          {t('card.conflict.keepMine')}
        </Button>
        <Button
          size="sm"
          variant="outline"
          onClick={onUseLatest}
          data-testid="card-conflict-latest"
        >
          {t('card.conflict.useLatest')}
        </Button>
      </div>
    </div>
  )
}
