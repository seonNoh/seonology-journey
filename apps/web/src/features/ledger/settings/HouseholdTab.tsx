import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useHouseholdSettingsPatch } from '@/api/ledger'
import type { HouseholdSettings } from '@/api/types'
import { useToast } from '@/components/Toast'
import { Button, Field, Input, Select, Skeleton } from '@/components/ui'
import { useErrorReporter } from '@/hooks/useErrorReporter'
import { LEDGER_CURRENCIES } from '@/lib/money'
import { Section } from '../LedgerFrame'
import { bpsToText, textToBps } from '../model'
import type { LedgerNames } from '../names'
import { Segmented } from '../Segmented'

const MODES = ['equal', 'income', 'custom'] as const
const DAYS = Array.from({ length: 28 }, (_, i) => String(i + 1))

export function HouseholdTab({ names }: { names: LedgerNames }) {
  const { t } = useTranslation()
  return (
    <Section id="household" title={t('bookSettings.tabs.household')}>
      {names.household && names.mySub && names.partnerSub ? (
        // 상대가 바꾸면 최신 값으로 다시 연다
        <Form
          key={names.household.version}
          settings={names.household}
          mySub={names.mySub}
          partnerSub={names.partnerSub}
          partnerName={names.partnerName}
        />
      ) : (
        <Skeleton className="h-64" />
      )}
    </Section>
  )
}

function Form({
  settings,
  mySub,
  partnerSub,
  partnerName,
}: {
  settings: HouseholdSettings
  mySub: string
  partnerSub: string
  partnerName: string
}) {
  const { t } = useTranslation()
  const { notify } = useToast()
  const report = useErrorReporter()
  const patch = useHouseholdSettingsPatch()
  const [f, setF] = useState({
    currency: settings.base_currency,
    day: String(settings.month_start_day),
    mode: settings.share_mode,
    share: bpsToText(settings.share_bps[mySub] ?? 5000),
    gross: settings.income_gross,
  })
  const set = (next: Partial<typeof f>) => setF((old) => ({ ...old, ...next }))
  const mine = textToBps(f.share)
  const custom = f.mode === 'custom'
  const submit = async () => {
    try {
      await patch.mutateAsync({
        version: settings.version,
        base_currency: f.currency,
        month_start_day: Number(f.day),
        share_mode: f.mode,
        income_gross: f.gross,
        ...(custom && mine !== null
          ? { share_bps: { [mySub]: mine, [partnerSub]: 10_000 - mine } }
          : f.mode === 'equal'
            ? { share_bps: { [mySub]: 5000, [partnerSub]: 5000 } }
            : {}),
      })
      notify(t('bookSettings.saved'), 'ok')
    } catch (e) {
      report(e, 'household')
    }
  }
  return (
    <form
      className="flex flex-col gap-4"
      data-testid="household-form"
      onSubmit={(e) => {
        e.preventDefault()
        void submit()
      }}
    >
      <Field label={t('bookSettings.household.currency')} htmlFor="household-currency">
        <Select
          id="household-currency"
          data-testid="household-currency"
          value={f.currency}
          onChange={(e) => set({ currency: e.target.value })}
        >
          {LEDGER_CURRENCIES.map((c) => (
            <option key={c}>{c}</option>
          ))}
        </Select>
      </Field>
      <Field
        label={t('bookSettings.household.startDay')}
        htmlFor="household-day"
        hint={t('bookSettings.household.startDayHint')}
      >
        <Select
          id="household-day"
          data-testid="household-day"
          value={f.day}
          onChange={(e) => set({ day: e.target.value })}
        >
          {DAYS.map((d) => (
            <option key={d} value={d}>
              {t('bookSettings.household.day', { day: d })}
            </option>
          ))}
        </Select>
      </Field>
      <Field
        label={t('bookSettings.household.mode')}
        htmlFor="household-mode"
        hint={t(`bookSettings.household.modeHint.${f.mode}`)}
      >
        <Select
          id="household-mode"
          data-testid="household-mode"
          value={f.mode}
          onChange={(e) => set({ mode: e.target.value as HouseholdSettings['share_mode'] })}
        >
          {MODES.map((m) => (
            <option key={m} value={m}>
              {t(`bookSettings.household.modes.${m}`)}
            </option>
          ))}
        </Select>
      </Field>
      {custom ? (
        <Field
          label={t('book.detail.myShare')}
          htmlFor="household-share"
          hint={
            mine === null
              ? t('book.detail.shareInvalid')
              : t('book.detail.partnerShare', {
                  name: partnerName,
                  percent: bpsToText(10_000 - mine),
                })
          }
        >
          <Input
            id="household-share"
            data-testid="household-share"
            inputMode="decimal"
            className="tabular-nums"
            value={f.share}
            aria-invalid={mine === null}
            onChange={(e) => set({ share: e.target.value })}
          />
        </Field>
      ) : null}
      <div className="flex flex-col gap-1">
        <span className="text-sub font-medium text-text-sub">
          {t('bookSettings.household.income')}
        </span>
        <Segmented
          label={t('bookSettings.household.income')}
          value={f.gross ? 'gross' : 'net'}
          options={[
            { key: 'net', label: t('bookSettings.household.net') },
            { key: 'gross', label: t('bookSettings.household.gross') },
          ]}
          onChange={(v) => set({ gross: v === 'gross' })}
          testId="household-income"
        />
      </div>
      <p className="text-sub text-muted">{t('bookSettings.household.pastHint')}</p>
      <Button
        type="submit"
        variant="primary"
        disabled={patch.isPending || (custom && mine === null)}
        data-testid="household-save"
      >
        {t('common.save')}
      </Button>
    </form>
  )
}
