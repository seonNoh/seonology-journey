import {
  forwardRef,
  type ButtonHTMLAttributes,
  type InputHTMLAttributes,
  type ReactNode,
  type SelectHTMLAttributes,
  type TextareaHTMLAttributes,
} from 'react'

type Variant = 'primary' | 'outline' | 'subtle' | 'danger' | 'ghost'
type Size = 'lg' | 'md' | 'sm'

const variantClass: Record<Variant, string> = {
  primary: 'bg-brand text-brand-on hover:bg-brand-text',
  outline: 'border border-brand-text text-brand-text bg-bg-raised hover:bg-brand-weak',
  subtle: 'bg-bg-weak text-text hover:bg-bg-soft',
  danger: 'border border-error text-error bg-bg-raised hover:bg-bg-weak',
  ghost: 'text-text hover:bg-bg-weak',
}

const sizeClass: Record<Size, string> = {
  lg: 'min-h-14 px-6 text-body',
  md: 'min-h-12 px-4 text-body',
  sm: 'hit-48 min-h-9 px-3 text-sub',
}

interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: Variant
  size?: Size
  block?: boolean
}

export const Button = forwardRef<HTMLButtonElement, ButtonProps>(function Button(
  { variant = 'subtle', size = 'md', block, className = '', type = 'button', ...rest },
  ref,
) {
  return (
    <button
      ref={ref}
      type={type}
      className={`motion-press inline-flex items-center justify-center gap-2 rounded-button font-semibold whitespace-nowrap ${variantClass[variant]} ${sizeClass[size]} ${block ? 'w-full' : ''} ${className}`}
      {...rest}
    />
  )
})

interface PillProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  active?: boolean
}

/** 알약 선택 버튼. 고르면 글자색 바탕으로 바뀐다 */
export const Pill = forwardRef<HTMLButtonElement, PillProps>(function Pill(
  { active, className = '', type = 'button', ...rest },
  ref,
) {
  return (
    <button
      ref={ref}
      type={type}
      aria-pressed={active}
      className={`hit-48 motion-press inline-flex min-h-10 items-center gap-2 rounded-pill border px-4 text-sub font-medium whitespace-nowrap ${
        active ? 'border-text bg-text text-bg' : 'border-line bg-bg text-text hover:bg-bg-weak'
      } ${className}`}
      {...rest}
    />
  )
})

type Tone = 'neutral' | 'primary' | 'ok' | 'warn' | 'danger'
const toneClass: Record<Tone, string> = {
  neutral: 'bg-bg-weak text-text-sub',
  primary: 'bg-brand-weak text-brand-text',
  ok: 'bg-bg-weak text-success-text',
  // 주황은 글자 대비가 모자라 점에만 쓴다
  warn: "bg-bg-weak text-text before:mr-1.5 before:h-2 before:w-2 before:rounded-full before:bg-warning before:content-['']",
  danger: 'border border-error bg-bg-raised text-error',
}

export function Badge({
  tone = 'neutral',
  children,
  className = '',
}: {
  tone?: Tone
  children: ReactNode
  className?: string
}) {
  return (
    <span
      className={`inline-flex items-center min-h-6 rounded-pill px-2 text-caption ${toneClass[tone]} ${className}`}
    >
      {children}
    </span>
  )
}

const controlBase =
  'w-full min-h-12 rounded-input border border-line-strong bg-bg px-4 text-body text-text placeholder:text-muted focus-visible:border-brand-text'

export const Input = forwardRef<HTMLInputElement, InputHTMLAttributes<HTMLInputElement>>(
  function Input({ className = '', ...rest }, ref) {
    return <input ref={ref} className={`${controlBase} ${className}`} {...rest} />
  },
)

export const Select = forwardRef<HTMLSelectElement, SelectHTMLAttributes<HTMLSelectElement>>(
  function Select({ className = '', ...rest }, ref) {
    return <select ref={ref} className={`${controlBase} ${className}`} {...rest} />
  },
)

export const Textarea = forwardRef<
  HTMLTextAreaElement,
  TextareaHTMLAttributes<HTMLTextAreaElement>
>(function Textarea({ className = '', ...rest }, ref) {
  return <textarea ref={ref} className={`${controlBase} py-3 ${className}`} {...rest} />
})

export function Field({
  label,
  htmlFor,
  children,
  hint,
}: {
  label: string
  htmlFor?: string
  children: ReactNode
  hint?: string
}) {
  return (
    <div className="flex flex-col gap-1">
      <label htmlFor={htmlFor} className="text-sub font-medium text-text-sub">
        {label}
      </label>
      {children}
      {hint ? <p className="text-caption text-muted">{hint}</p> : null}
    </div>
  )
}

/** 켜짐·꺼짐 스위치. 상태는 색과 글자 두 가지로 알린다 */
export function Toggle({
  checked,
  onChange,
  label,
  disabled,
  id,
}: {
  checked: boolean
  onChange: (v: boolean) => void
  label: string
  disabled?: boolean
  id?: string
}) {
  return (
    <button
      id={id}
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      disabled={disabled}
      onClick={() => onChange(!checked)}
      className={`hit-48 motion-press inline-flex min-h-9 items-center gap-2 rounded-pill border px-3 text-sub font-medium ${
        checked
          ? 'border-brand-text bg-brand-weak text-brand-text'
          : 'border-line-strong text-text-sub'
      }`}
    >
      <span
        className={`h-3 w-3 rounded-full ${checked ? 'bg-brand-text' : 'border border-line-strong bg-bg'}`}
      />
      {checked ? 'ON' : 'OFF'}
    </button>
  )
}

export function Spinner({ label }: { label: string }) {
  return (
    <div role="status" className="flex items-center justify-center py-12 text-sub text-muted">
      {label}
    </div>
  )
}

export function Skeleton({ className = '' }: { className?: string }) {
  return <div aria-hidden className={`rounded-input bg-bg-weak ${className}`} />
}

export function EmptyState({
  title,
  body,
  action,
}: {
  title: string
  body?: string
  action?: ReactNode
}) {
  return (
    <div className="flex flex-col items-start gap-2 border-t border-line py-9">
      <p className="text-title">{title}</p>
      {body ? <p className="text-body text-muted">{body}</p> : null}
      {action}
    </div>
  )
}

export function ErrorNotice({
  text,
  onRetry,
  retryLabel,
}: {
  text: string
  onRetry?: () => void
  retryLabel?: string
}) {
  return (
    <div
      role="alert"
      className="flex items-center justify-between gap-4 rounded-button border border-error px-4 py-3 text-sub text-error"
    >
      <span>{text}</span>
      {onRetry ? (
        <Button size="sm" variant="danger" onClick={onRetry}>
          {retryLabel}
        </Button>
      ) : null}
    </div>
  )
}
