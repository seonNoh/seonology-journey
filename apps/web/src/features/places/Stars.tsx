import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { Icon } from '@/components/Icon'

/** 평균 별점. 평가가 없으면 그리지 않는다 */
export function Stars({ value }: { value: number | null | undefined }) {
  const { t } = useTranslation()
  if (value === null || value === undefined) return null
  const n = value.toFixed(1)
  return (
    <span
      role="img"
      aria-label={t('places.stars', { n })}
      className="inline-flex items-center gap-1 text-sub font-semibold tabular-nums"
      data-testid="stars"
    >
      <Icon name="star-filled" size={16} />
      {n}
    </span>
  )
}

/** 1~5점을 고른다. 고른 별을 한 번 더 누르면 지운다(null) */
export function StarsInput({
  value,
  onChange,
  label,
  disabled,
}: {
  value: number | null
  onChange: (stars: number | null) => void
  label: string
  disabled?: boolean
}) {
  const { t } = useTranslation()
  const name = useId()
  return (
    <div role="radiogroup" aria-label={label} className="flex" data-testid="stars-input">
      {[1, 2, 3, 4, 5].map((n) => (
        <label
          key={n}
          title={n === value ? t('places.clearStars') : undefined}
          className={`flex h-12 w-12 items-center justify-center rounded-pill has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-brand-text ${
            disabled ? 'opacity-40' : 'motion-press cursor-pointer hover:bg-bg-weak'
          }`}
        >
          <input
            type="radio"
            name={name}
            className="sr-only"
            aria-label={t('places.stars', { n })}
            checked={n === value}
            disabled={disabled}
            onChange={() => onChange(n)}
            onClick={() => {
              if (n === value) onChange(null)
            }}
          />
          <Icon
            name={value !== null && n <= value ? 'star-filled' : 'star'}
            size={24}
            className={value !== null && n <= value ? 'text-text' : 'text-icon-soft'}
          />
        </label>
      ))}
    </div>
  )
}
