import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import type { AreaWeather, PlaceRecommendation, RecommendReason, SavedPlace } from '@/api/types'
import { Icon } from '@/components/Icon'
import { Badge, Button } from '@/components/ui'
import { PlaceAttribution } from '@/features/places/Attribution'
import { placeName } from '@/features/places/placeMeta'
import { PlaceRow } from '@/features/places/PlaceRow'
import { useDeferredDismiss } from './dismiss'
import { reasonTexts, SKY_ICON, skyOf } from './model'

export function Reasons({ reasons }: { reasons: readonly RecommendReason[] }) {
  const { t } = useTranslation()
  const { top, snow } = reasonTexts(t, reasons)
  if (top.length + snow.length === 0) return null
  return (
    <ul className="flex min-w-0 flex-wrap gap-2" data-testid="reasons">
      {snow.map((text) => (
        <li key={text} data-testid="reason-snow">
          <Badge tone="warn">{text}</Badge>
        </li>
      ))}
      {top.map((text) => (
        <li key={text} data-testid="reason">
          <Badge>{text}</Badge>
        </li>
      ))}
    </ul>
  )
}

/** 저장된 장소의 추천 한 줄. Google 결과에는 쓰지 않는다 */
export function RecommendItem({
  item,
  selected,
  onHover,
  children,
}: {
  item: PlaceRecommendation
  selected?: boolean
  onHover?: (id: string | null) => void
  children?: ReactNode
}) {
  const { t, i18n } = useTranslation()
  const dismiss = useDeferredDismiss()
  const { place } = item
  const name = placeName(place, i18n.language)
  return (
    <li id={`discover-${place.id}`} data-testid="recommend-item" data-place={place.id}>
      <PlaceRow place={place} to={`/places/${place.id}`} selected={selected} onHover={onHover} />
      <div className="flex flex-col gap-3 px-4 pb-3">
        {children}
        <div className="flex flex-wrap items-center justify-between gap-2">
          <Reasons reasons={item.reasons} />
          <Button
            size="sm"
            variant="ghost"
            className="-mr-3 ml-auto text-muted"
            aria-label={t('discover.dismissPlace', { name })}
            onClick={() => dismiss(place.id, name)}
            data-testid="dismiss"
          >
            <Icon name="eye-off" size={16} />
            {t('discover.dismiss')}
          </Button>
        </div>
      </div>
    </li>
  )
}

/** 하루의 날씨. 출처(`WeatherAttribution`)는 부르는 쪽에서 옆에 둔다 */
export function DayWeather({ weather: w, label }: { weather: AreaWeather; label: string }) {
  const { t } = useTranslation()
  const sky = skyOf(w.code)
  const facts = [
    typeof w.temp_max === 'number' && typeof w.temp_min === 'number'
      ? t('discover.weather.temp', { max: Math.round(w.temp_max), min: Math.round(w.temp_min) })
      : null,
    typeof w.rain_prob === 'number'
      ? t('discover.weather.rainProb', { percent: w.rain_prob })
      : null,
    w.snow_cm ? t('discover.weather.snowCm', { cm: Math.round(w.snow_cm * 10) / 10 }) : null,
  ].filter((s): s is string => s !== null)
  return (
    <div className="flex items-center gap-2 text-sub" data-testid="day-weather">
      <span className="shrink-0 font-semibold">{label}</span>
      {sky ? <Icon name={SKY_ICON[sky]} size={20} label={t(`discover.weather.${sky}`)} /> : null}
      <span className="min-w-0 tabular-nums text-text-sub">{facts.join(' · ')}</span>
    </div>
  )
}

/** 목록에 나온 자료의 출처를 한 번씩만 적는다 */
export function SourceNotes({ places }: { places: readonly SavedPlace[] }) {
  const unique = new Map(places.map((p) => [`${p.source}:${p.attribution ?? ''}`, p]))
  return (
    <div className="flex flex-wrap gap-x-3 gap-y-1" data-testid="source-notes">
      {[...unique].map(([key, place]) => (
        <PlaceAttribution key={key} place={place} />
      ))}
    </div>
  )
}
