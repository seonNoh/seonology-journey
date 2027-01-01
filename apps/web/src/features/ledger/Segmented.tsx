/** 둘이나 셋 가운데 하나를 한 번에 고르는 단추 */
export function Segmented<K extends string>({
  label,
  value,
  options,
  onChange,
  disabled,
  testId,
}: {
  label: string
  value: K
  options: readonly { key: K; label: string }[]
  onChange: (key: K) => void
  disabled?: boolean
  testId?: string
}) {
  return (
    <div role="group" aria-label={label} className="flex rounded-input bg-bg-weak p-1">
      {options.map((o) => (
        <button
          key={o.key}
          type="button"
          aria-pressed={value === o.key}
          disabled={disabled}
          onClick={() => onChange(o.key)}
          data-testid={testId && `${testId}-${o.key}`}
          className={`motion-press min-h-12 min-w-0 flex-1 rounded-cell px-2 text-body font-semibold ${
            value === o.key ? 'bg-bg text-text elevation-card' : 'text-text-sub'
          }`}
        >
          {o.label}
        </button>
      ))}
    </div>
  )
}
