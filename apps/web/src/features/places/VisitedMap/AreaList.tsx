import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { VisitedArea } from '@/api/types'
import { useAmountText } from '@/app/amounts'
import { Icon } from '@/components/Icon'
import { ListRow } from '@/components/ListRow'
import { formatDateDots } from '@/lib/format'
import { localName } from '../placeMeta'
import { LEVEL_OPACITY, levelOf, type Level } from './areaModel'
import type { Region } from './topo'

/** 지도와 같은 색의 네모. 뜻은 옆의 글자가 전한다 */
export function Swatch({ level }: { level: Level }) {
  return (
    <svg width="20" height="20" viewBox="0 0 20 20" aria-hidden className="shrink-0">
      <rect
        x="1"
        y="1"
        width="18"
        height="18"
        rx="4"
        className="fill-brand stroke-text"
        fillOpacity={LEVEL_OPACITY[level]}
      />
    </svg>
  )
}

/** 지도와 같은 내용의 목록. 자판으로 지역을 고르는 곳이다 */
export function AreaList({
  areas,
  unvisited,
  selected,
  onSelect,
  prefectureName,
}: {
  areas: readonly VisitedArea[]
  /** 아직 가지 않은 지역. 전국에서는 1,800곳이 넘어 넘기지 않는다 */
  unvisited: readonly Region[]
  selected: string | null
  onSelect: (code: string) => void
  prefectureName: (code: string, original: string) => string
}) {
  const { t, i18n } = useTranslation()
  const amount = useAmountText()
  const [open, setOpen] = useState(false)
  return (
    <>
      {areas.length ? (
        <ul data-testid="area-list">
          {areas.map((a) => (
            <li key={a.code} data-area-code={a.code}>
              <ListRow
                leading={<Swatch level={levelOf(a.visit_count)} />}
                title={localName(a.name, i18n.language)}
                subtitle={`${prefectureName(a.code, a.prefecture)} · ${formatDateDots(a.last_on)}`}
                trailing={
                  <span className="flex flex-col">
                    <span className="font-semibold">{t('areas.times', { n: a.visit_count })}</span>
                    <span className="text-sub text-muted">{amount(a.spent_minor_jpy, 'JPY')}</span>
                  </span>
                }
                selected={a.code === selected}
                onClick={() => onSelect(a.code)}
                testId="area-row"
              />
            </li>
          ))}
        </ul>
      ) : (
        <p className="px-4 py-6 text-body text-muted" data-testid="area-list-empty">
          {t('areas.empty')}
        </p>
      )}
      {unvisited.length ? (
        <div className="border-t border-line">
          <button
            type="button"
            aria-expanded={open}
            aria-controls="area-unvisited-list"
            data-testid="area-unvisited-toggle"
            onClick={() => setOpen(!open)}
            className="motion-press flex min-h-12 w-full items-center justify-between px-4 text-left text-body hover:bg-bg-weak"
          >
            {t('areas.unvisited', { n: unvisited.length })}
            <span className={open ? 'rotate-180' : ''}>
              <Icon name="chevron-down" size={20} />
            </span>
          </button>
          <ul id="area-unvisited-list" hidden={!open}>
            {open
              ? unvisited.map((r) => (
                  <li key={r.code} data-area-code={r.code}>
                    <ListRow
                      title={r.name}
                      selected={r.code === selected}
                      onClick={() => onSelect(r.code)}
                      testId="area-unvisited-row"
                    />
                  </li>
                ))
              : null}
          </ul>
        </div>
      ) : null}
    </>
  )
}
