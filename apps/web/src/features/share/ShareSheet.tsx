import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { SHARE_DEFAULT_DAYS, SHARE_MAX_DAYS, useShareMutations, useShares } from '@/api/shares'
import type { ShareLink } from '@/api/types'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { Sheet } from '@/components/Sheet'
import { useToast } from '@/components/Toast'
import { Button, ErrorNotice, Field, Input, Select, Spinner, Toggle } from '@/components/ui'
import { errorText, useErrorReporter } from '@/hooks/useErrorReporter'
import { formatDateTime } from '@/lib/format'
import type { ShareSheetProps, ShareTarget } from './types'

const DAYS = [1, 7, SHARE_DEFAULT_DAYS, 30, SHARE_MAX_DAYS]

/** 공유 링크를 만들고, 만든 링크를 중지하는 시트 */
export default function ShareSheet({ open, onClose, target }: ShareSheetProps) {
  const { t } = useTranslation()
  return (
    <Sheet open={open} onClose={onClose} title={t('share.title')}>
      {/* 닫으면 함께 사라지므로 링크 주소가 남지 않는다 */}
      <ShareBody target={target} />
    </Sheet>
  )
}

function ShareBody({ target }: { target: ShareTarget }) {
  const { t } = useTranslation()
  const { revoke } = useShareMutations()
  const report = useErrorReporter()
  const { notify } = useToast()
  const shares = useShares()
  /** 방금 만든 링크. 주소는 이 응답에만 있으므로 화면에만 두고 어디에도 저장하지 않는다 */
  const [made, setMade] = useState<{ id: string; url: string } | null>(null)
  const [stopping, setStopping] = useState<ShareLink | null>(null)
  const [now] = useState(Date.now)

  const active = shares.data?.filter(
    (s) =>
      !s.revoked_at &&
      Date.parse(s.expires_at) > now &&
      (target.kind === 'trip' ? s.trip_id === target.tripId : s.album_id === target.albumId),
  )
  const stop = async (link: ShareLink) => {
    setStopping(null)
    try {
      await revoke.mutateAsync(link.id)
      setMade((cur) => (cur?.id === link.id ? null : cur))
      notify(t('share.stopped'), 'ok')
    } catch (e) {
      report(e)
    }
  }

  return (
    <div className="flex flex-col gap-8" data-testid="share-sheet">
      {made ? (
        <MadeLink url={made.url} />
      ) : (
        <CreateForm target={target} onMade={(id, url) => setMade({ id, url })} />
      )}
      <section className="flex flex-col gap-2">
        <h3 className="text-body font-semibold">{t('share.active')}</h3>
        {active ? (
          active.length > 0 ? (
            <ul className="divide-y divide-line">
              {active.map((s) => (
                <LinkRow
                  key={s.id}
                  link={s}
                  disabled={revoke.isPending}
                  onStop={() => setStopping(s)}
                />
              ))}
            </ul>
          ) : (
            <p className="text-sub text-muted">{t('share.none')}</p>
          )
        ) : shares.isError ? (
          <ErrorNotice
            text={errorText(t, shares.error)}
            onRetry={() => void shares.refetch()}
            retryLabel={t('common.retry')}
          />
        ) : (
          <Spinner label={t('common.loading')} />
        )}
      </section>
      <ConfirmDialog
        open={!!stopping}
        tone="danger"
        title={t('share.stopTitle')}
        message={t('share.stopMessage')}
        confirmLabel={t('share.stop')}
        cancelLabel={t('common.cancel')}
        onCancel={() => setStopping(null)}
        onConfirm={() => stopping && void stop(stopping)}
      />
    </div>
  )
}

function CreateForm({
  target,
  onMade,
}: {
  target: ShareTarget
  onMade: (id: string, url: string) => void
}) {
  const { t } = useTranslation()
  const { create } = useShareMutations()
  const report = useErrorReporter()
  const { notify } = useToast()
  const [title, setTitle] = useState(target.title)
  const [days, setDays] = useState(SHARE_DEFAULT_DAYS)
  const [plan, setPlan] = useState(false)
  const [original, setOriginal] = useState(false)

  const submit = async () => {
    try {
      const link = await create.mutateAsync({
        ...(target.kind === 'trip'
          ? { kind: 'trip', trip_id: target.tripId, include_plan: plan }
          : { kind: 'album', album_id: target.albumId }),
        title: title.trim(),
        allow_original: original,
        expires_in_days: days,
      })
      // 주소는 처음 만든 응답에만 있다. 같은 번호로 다시 처리된 응답에는 없다
      if (link.url) onMade(link.id, link.url)
      else notify(t('share.noUrl'), 'error')
    } catch (e) {
      report(e)
    }
  }

  return (
    <form
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        if (title.trim() && !create.isPending) void submit()
      }}
    >
      <p className="text-body text-muted">{t('share.intro')}</p>
      <Field label={t('share.name')} htmlFor="share-name">
        <Input
          id="share-name"
          data-testid="share-name"
          value={title}
          onChange={(e) => setTitle(e.target.value)}
        />
      </Field>
      <Field label={t('share.expires')} htmlFor="share-days">
        <Select
          id="share-days"
          data-testid="share-days"
          value={days}
          onChange={(e) => setDays(Number(e.target.value))}
        >
          {DAYS.map((n) => (
            <option key={n} value={n}>
              {t('share.days', { count: n })}
            </option>
          ))}
        </Select>
      </Field>
      {/* 앨범에는 일정이 없다 */}
      {target.kind === 'trip' ? (
        <Option
          label={t('share.plan')}
          hint={t('share.planHint')}
          checked={plan}
          onChange={setPlan}
        />
      ) : null}
      <Option
        label={t('share.original')}
        hint={t('share.originalHint')}
        checked={original}
        onChange={setOriginal}
      />
      <Button
        type="submit"
        variant="primary"
        disabled={!title.trim() || create.isPending}
        data-testid="share-create"
      >
        {create.isPending ? t('share.creating') : t('share.create')}
      </Button>
    </form>
  )
}

function Option({
  label,
  hint,
  checked,
  onChange,
}: {
  label: string
  hint: string
  checked: boolean
  onChange: (v: boolean) => void
}) {
  return (
    <div className="flex items-center justify-between gap-4">
      <div className="min-w-0">
        <p className="text-body font-medium">{label}</p>
        <p className="text-sub text-muted">{hint}</p>
      </div>
      <span className="shrink-0">
        <Toggle label={label} checked={checked} onChange={onChange} />
      </span>
    </div>
  )
}

/** 만든 직후에만 보이는 링크 주소 */
function MadeLink({ url }: { url: string }) {
  const { t } = useTranslation()
  const { notify } = useToast()
  const input = useRef<HTMLInputElement>(null)
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(url)
      notify(t('share.copied'), 'ok')
    } catch {
      input.current?.select()
      notify(t('share.copyFailed'), 'error')
    }
  }
  return (
    <div className="flex flex-col gap-3">
      <Field label={t('share.url')} htmlFor="share-url">
        <div className="flex gap-2">
          <Input
            ref={input}
            id="share-url"
            data-testid="share-url"
            readOnly
            autoComplete="off"
            value={url}
            onFocus={(e) => e.target.select()}
            className="min-w-0 flex-1"
          />
          <Button variant="primary" onClick={() => void copy()} data-testid="share-copy">
            {t('share.copy')}
          </Button>
        </div>
      </Field>
      <p role="status" className="text-sub text-text">
        {t('share.once')}
      </p>
    </div>
  )
}

function LinkRow({
  link,
  disabled,
  onStop,
}: {
  link: ShareLink
  disabled: boolean
  onStop: () => void
}) {
  const { t } = useTranslation()
  const tz = Intl.DateTimeFormat().resolvedOptions().timeZone
  return (
    <li className="flex items-center justify-between gap-4 py-3" data-testid="share-link">
      <div className="min-w-0">
        <p className="text-body font-semibold [overflow-wrap:anywhere]">{link.title}</p>
        <p className="text-sub tabular-nums text-muted">
          {[
            t('share.until', { at: formatDateTime(link.expires_at, tz) }),
            t('share.views', { count: link.view_count }),
            link.include_plan && t('share.plan'),
            link.allow_original && t('share.original'),
          ]
            .filter(Boolean)
            .join(' · ')}
        </p>
      </div>
      <Button
        size="sm"
        variant="danger"
        disabled={disabled}
        onClick={onStop}
        aria-label={t('share.stopLabel', { title: link.title })}
        data-testid="share-stop"
      >
        {t('share.stop')}
      </Button>
    </li>
  )
}
