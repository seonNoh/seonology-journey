import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { AccountKind, LedgerAccount } from '@/api/types'
import { Card } from '@/components/Card'
import { Chip } from '@/components/Chip'
import { Icon, type IconName } from '@/components/Icon'
import { useMoneyText } from '@/components/TransactionRow'
import { Button, EmptyState } from '@/components/ui'
import { Section } from '../LedgerFrame'
import type { LedgerNames } from '../names'
import { AccountSheet, BalanceSheet } from './AccountSheet'

const ICONS: Record<AccountKind, IconName> = {
  cash: 'banknote',
  bank: 'landmark',
  credit_card: 'credit-card',
  debit_card: 'credit-card',
  transit_card: 'train-front',
  e_money: 'smartphone',
  points: 'coins',
  investment: 'trending-up',
  loan: 'hand-coins',
  receivable: 'users',
}

export function AccountsTab({ names }: { names: LedgerNames }) {
  const { t } = useTranslation()
  const money = useMoneyText()
  const [closed, setClosed] = useState(false)
  const [editing, setEditing] = useState<LedgerAccount | 'new' | null>(null)
  const [balancing, setBalancing] = useState<LedgerAccount | null>(null)
  const rows = names.accounts.filter((a) => closed || !a.closed_at)
  /** 잔액만 공개한 계정은 주인만 고친다 */
  const canEdit = (a: LedgerAccount) => a.visibility === 'shared' || a.owner_sub === names.mySub
  return (
    <Section
      id="accounts"
      title={t('bookSettings.tabs.accounts')}
      action={
        <Button size="sm" onClick={() => setEditing('new')} data-testid="account-add">
          {t('bookSettings.account.add')}
        </Button>
      }
    >
      <Chip
        className="self-start"
        selected={closed}
        onClick={() => setClosed((v) => !v)}
        data-testid="accounts-closed"
      >
        {t('bookSettings.account.showClosed')}
      </Chip>
      {rows.length === 0 ? (
        <EmptyState
          title={t('bookSettings.account.empty')}
          body={t('bookSettings.account.emptyBody')}
        />
      ) : (
        <Card padded={false} className="divide-y divide-line">
          {rows.map((a) => (
            <div key={a.id} className="flex flex-col px-4 py-3" data-testid="account-row">
              <div className="flex items-center gap-3">
                <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-input bg-bg-weak text-text-sub">
                  <Icon name={ICONS[a.kind]} size={20} />
                </span>
                <div className="flex min-w-0 flex-1 flex-col">
                  <span className="truncate text-body font-semibold">{a.name}</span>
                  <span className="text-sub text-muted">
                    {[
                      t(`bookSettings.account.kinds.${a.kind}`),
                      names.personName(a.owner_sub),
                      a.mask,
                      a.visibility === 'shared'
                        ? null
                        : t(`bookSettings.account.visibility.${a.visibility}`),
                      a.closed_at ? t('bookSettings.account.closed') : null,
                    ]
                      .filter(Boolean)
                      .join(' · ')}
                  </span>
                </div>
                <span
                  className="shrink-0 text-right text-body font-semibold tabular-nums"
                  data-testid="account-balance"
                >
                  {money({ minor: a.balance_minor, currency: a.currency })}
                </span>
              </div>
              {canEdit(a) ? (
                <div className="flex justify-end gap-2">
                  <Button
                    size="sm"
                    variant="ghost"
                    onClick={() => setBalancing(a)}
                    aria-label={t('bookSettings.account.balanceOf', { name: a.name })}
                    data-testid="account-balance-open"
                  >
                    {t('bookSettings.account.adjust')}
                  </Button>
                  <Button
                    size="sm"
                    variant="ghost"
                    onClick={() => setEditing(a)}
                    aria-label={t('bookSettings.editOf', { name: a.name })}
                    data-testid="account-edit"
                  >
                    {t('common.edit')}
                  </Button>
                </div>
              ) : null}
            </div>
          ))}
        </Card>
      )}
      {editing ? (
        <AccountSheet
          key={editing === 'new' ? 'new' : editing.id}
          account={editing === 'new' ? null : editing}
          names={names}
          onClose={() => setEditing(null)}
        />
      ) : null}
      {balancing ? (
        <BalanceSheet account={balancing} names={names} onClose={() => setBalancing(null)} />
      ) : null}
    </Section>
  )
}
