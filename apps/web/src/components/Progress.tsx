type Tone = 'brand' | 'success' | 'warning' | 'error'

interface ProgressProps {
  value: number
  max?: number
  /** 무엇의 진행인지 */
  label: string
  /** 값과 남은 양을 적은 글자. 색과 길이만으로 뜻을 전하지 않는다 */
  valueText: string
  tone?: Tone
  className?: string
}

const barTone: Record<Tone, string> = {
  brand: 'bg-brand',
  success: 'bg-success',
  warning: 'bg-warning',
  error: 'bg-error',
}
const ringTone: Record<Tone, string> = {
  brand: 'text-brand',
  success: 'text-success',
  warning: 'text-warning',
  error: 'text-error',
}

const ratio = (value: number, max: number) =>
  max > 0 && Number.isFinite(value) ? Math.min(1, Math.max(0, value / max)) : 0

const aria = (value: number, max: number, label: string, valueText: string) => ({
  role: 'progressbar',
  'aria-label': label,
  'aria-valuemin': 0,
  'aria-valuemax': 100,
  'aria-valuenow': Math.round(ratio(value, max) * 100),
  'aria-valuetext': valueText,
})

/** 높이 8의 진행 막대 */
export function Progress({
  value,
  max = 100,
  label,
  valueText,
  tone = 'brand',
  className = '',
}: ProgressProps) {
  return (
    <div className={`flex flex-col gap-2 ${className}`}>
      <div className="flex items-baseline justify-between gap-3 text-sub" aria-hidden>
        <span className="min-w-0 text-text">{label}</span>
        <span className="shrink-0 text-right tabular-nums text-muted">{valueText}</span>
      </div>
      <div
        {...aria(value, max, label, valueText)}
        className="h-2 overflow-hidden rounded-pill bg-bg-soft"
      >
        <div
          className={`motion-change h-full rounded-pill ${barTone[tone]}`}
          style={{ width: `${ratio(value, max) * 100}%` }}
        />
      </div>
    </div>
  )
}

const RADIUS = 21
const LENGTH = 2 * Math.PI * RADIUS

/** 지름 48의 진행 고리 */
export function Ring({
  value,
  max = 100,
  label,
  valueText,
  tone = 'brand',
  className = '',
}: ProgressProps) {
  return (
    <div className={`flex items-center gap-3 ${className}`}>
      <div {...aria(value, max, label, valueText)} className="h-12 w-12 shrink-0">
        <svg viewBox="0 0 48 48" className="h-12 w-12 -rotate-90" aria-hidden>
          <circle
            cx="24"
            cy="24"
            r={RADIUS}
            fill="none"
            strokeWidth="6"
            className="text-bg-soft"
            stroke="currentColor"
          />
          <circle
            cx="24"
            cy="24"
            r={RADIUS}
            fill="none"
            strokeWidth="6"
            strokeLinecap="round"
            strokeDasharray={LENGTH}
            strokeDashoffset={LENGTH * (1 - ratio(value, max))}
            className={`motion-change ${ringTone[tone]} ${ratio(value, max) === 0 ? 'opacity-0' : ''}`}
            stroke="currentColor"
          />
        </svg>
      </div>
      <div className="flex min-w-0 flex-col" aria-hidden>
        <span className="text-sub text-muted">{label}</span>
        <span className="text-body font-semibold tabular-nums">{valueText}</span>
      </div>
    </div>
  )
}
