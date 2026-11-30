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
  primary: 'bg-primary text-on-primary hover:bg-primary-hover',
  outline: 'border border-primary text-primary bg-white hover:bg-primary-tint',
  subtle: 'bg-gray-05 text-gray-100 hover:bg-gray-10 active:bg-gray-20',
  danger: 'border border-danger text-danger bg-white hover:bg-gray-05',
  ghost: 'text-gray-100 hover:bg-gray-05',
}

const sizeClass: Record<Size, string> = {
  lg: 'min-h-[50px] px-4 text-body lg:text-base16',
  md: 'min-h-10 px-4 text-body lg:text-base16',
  sm: 'min-h-8 px-3 text-sub',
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
      className={`inline-flex items-center justify-center gap-2 rounded-md font-medium whitespace-nowrap ${variantClass[variant]} ${sizeClass[size]} ${block ? 'w-full' : ''} ${className}`}
      {...rest}
    />
  )
})

interface PillProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  active?: boolean
}

/** 50px 알약. 활성은 1px 딥블루 외곽선과 글자색(Hopper 상단 선택기) */
export const Pill = forwardRef<HTMLButtonElement, PillProps>(function Pill(
  { active, className = '', type = 'button', ...rest },
  ref,
) {
  return (
    <button
      ref={ref}
      type={type}
      aria-pressed={active}
      className={`inline-flex min-h-10 items-center gap-2 rounded-pill border px-4 text-body font-medium whitespace-nowrap lg:text-base16 ${
        active
          ? 'border-primary text-primary bg-white'
          : 'border-transparent text-gray-100 hover:bg-gray-05'
      } ${className}`}
      {...rest}
    />
  )
})

type Tone = 'neutral' | 'primary' | 'ok' | 'warn' | 'danger'
const toneClass: Record<Tone, string> = {
  neutral: 'bg-gray-05 text-gray-80',
  primary: 'bg-primary-tint text-primary',
  ok: 'bg-ok-tint text-ok',
  warn: 'bg-warn-tint text-warn',
  danger: 'bg-white text-danger border border-danger',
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
      className={`inline-flex items-center rounded-pill px-2 text-caption font-medium leading-5 ${toneClass[tone]} ${className}`}
    >
      {children}
    </span>
  )
}

const controlBase =
  'w-full min-h-[50px] rounded-md border border-line bg-white px-4 text-body text-gray-100 placeholder:text-caption lg:text-base16 focus-visible:border-primary'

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
      <label htmlFor={htmlFor} className="text-sub font-medium text-gray-80">
        {label}
      </label>
      {children}
      {hint ? <p className="text-caption text-gray-80">{hint}</p> : null}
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
      className={`inline-flex min-h-8 items-center gap-2 rounded-pill border px-3 text-sub font-medium ${
        checked ? 'border-primary bg-primary-tint text-primary' : 'border-line text-gray-80'
      }`}
    >
      <span
        className={`h-3 w-3 rounded-full ${checked ? 'bg-primary' : 'border border-caption bg-white'}`}
      />
      {checked ? 'ON' : 'OFF'}
    </button>
  )
}

export function Spinner({ label }: { label: string }) {
  return (
    <div role="status" className="flex items-center justify-center py-12 text-sub text-gray-80">
      {label}
    </div>
  )
}

export function Skeleton({ className = '' }: { className?: string }) {
  return <div aria-hidden className={`rounded-card bg-gray-05 ${className}`} />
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
      <p className="text-head font-medium lg:text-h2">{title}</p>
      {body ? <p className="text-sub text-gray-80 lg:text-body">{body}</p> : null}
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
      className="flex items-center justify-between gap-4 rounded-card border border-danger px-4 py-3 text-sub text-danger"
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
