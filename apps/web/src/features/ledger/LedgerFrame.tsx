import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { useTranslation } from 'react-i18next'
import { HeaderPortal } from '@/components/HeaderSlots'
import { Icon, type IconName } from '@/components/Icon'

/** 가계부 하위 화면의 틀. 넓은 화면에는 위쪽 막대의 뒤로 버튼이 없어 가계부로 가는 링크를 둔다 */
export function LedgerFrame({
  title,
  testId,
  actions,
  children,
}: {
  title: string
  testId: string
  actions?: ReactNode
  children: ReactNode
}) {
  const { t } = useTranslation()
  return (
    <div
      className="mx-auto flex w-full max-w-[720px] flex-col gap-6 px-4 py-6 lg:px-8"
      data-testid={testId}
    >
      <HeaderPortal slot="title">{title}</HeaderPortal>
      <div className="hidden flex-col gap-1 lg:flex">
        <Link
          to="/ledger"
          className="flex min-h-12 items-center gap-1 self-start text-sub font-semibold text-brand-text"
        >
          <Icon name="chevron-left" size={20} />
          {t('nav.ledger')}
        </Link>
      </div>
      <div className="flex items-center justify-between gap-3 max-lg:justify-end">
        <h1 className="text-title-lg max-lg:sr-only">{title}</h1>
        {actions}
      </div>
      {children}
    </div>
  )
}

export function Section({
  id,
  title,
  action,
  children,
}: {
  id: string
  title: string
  action?: ReactNode
  children: ReactNode
}) {
  return (
    <section aria-labelledby={id} className="flex flex-col gap-3">
      <div className="flex min-h-12 items-center justify-between gap-3">
        <h2 id={id} className="min-w-0 text-title">
          {title}
        </h2>
        {action}
      </div>
      {children}
    </section>
  )
}

/** 이전과 다음으로 옮기는 기간 */
export function Stepper({
  label,
  text,
  onMove,
  testId,
}: {
  /** 무엇의 기간인지 */
  label: string
  text: string
  onMove: (step: 1 | -1) => void
  testId?: string
}) {
  const { t } = useTranslation()
  const button = (step: 1 | -1, name: string, icon: IconName) => (
    <button
      type="button"
      aria-label={name}
      onClick={() => onMove(step)}
      className="motion-press flex h-12 w-12 shrink-0 items-center justify-center rounded-pill text-text-sub hover:bg-bg-weak active:bg-bg-soft"
    >
      <Icon name={icon} size={20} />
    </button>
  )
  return (
    <div role="group" aria-label={label} className="flex items-center" data-testid={testId}>
      {button(-1, t('book.previous'), 'chevron-left')}
      <span aria-live="polite" className="min-w-0 text-center text-body font-semibold tabular-nums">
        {text}
      </span>
      {button(1, t('book.next'), 'chevron-right')}
    </div>
  )
}

/** 이름과 값 한 줄. 값은 오른쪽을 맞춘다 */
export function Fact({
  label,
  value,
  tone,
  testId,
}: {
  label: ReactNode
  value: ReactNode
  tone?: 'error'
  testId?: string
}) {
  return (
    <div className="flex min-h-12 items-center justify-between gap-3 py-2">
      <dt className="text-sub text-muted">{label}</dt>
      <dd
        data-testid={testId}
        className={`m-0 text-right text-body font-semibold tabular-nums ${tone === 'error' ? 'text-error' : 'text-text'}`}
      >
        {value}
      </dd>
    </div>
  )
}
