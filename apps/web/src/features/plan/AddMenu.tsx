import { useTranslation } from 'react-i18next'
import {
  bedOutline,
  bookmarkOutline,
  calendarOutline,
  documentTextOutline,
  ellipsisVertical,
  restaurantOutline,
  searchOutline as searchIcon,
  trainOutline,
} from 'ionicons/icons'
import type { CardCategory } from '@/api/types'
import { ActionItem, Sheet } from '@/components/Sheet'

export type AddChoice =
  | { kind: 'card'; category: CardCategory; voucher?: boolean }
  | { kind: 'transit-search' }
  | { kind: 'lodging-search' }

/** 카드 추가 액션 시트: 항목 최소 높이 50px(mobilekit `.action-button-list`) */
export function AddMenu({
  open,
  onClose,
  onChoose,
}: {
  open: boolean
  onClose: () => void
  onChoose: (c: AddChoice) => void
}) {
  const { t } = useTranslation()
  const items: { key: string; icon: string; label: string; choice: AddChoice }[] = [
    {
      key: 'schedule',
      icon: calendarOutline,
      label: t('add.schedule'),
      choice: { kind: 'card', category: 'schedule' },
    },
    {
      key: 'transit',
      icon: trainOutline,
      label: t('add.transit'),
      choice: { kind: 'card', category: 'transit' },
    },
    {
      key: 'transit-search',
      icon: searchIcon,
      label: t('add.transitSearch'),
      choice: { kind: 'transit-search' },
    },
    {
      key: 'lodging',
      icon: bedOutline,
      label: t('add.lodging'),
      choice: { kind: 'card', category: 'lodging' },
    },
    {
      key: 'lodging-search',
      icon: searchIcon,
      label: t('add.lodgingSearch'),
      choice: { kind: 'lodging-search' },
    },
    {
      key: 'dining',
      icon: restaurantOutline,
      label: t('add.dining'),
      choice: { kind: 'card', category: 'dining' },
    },
    {
      key: 'visit_candidate',
      icon: bookmarkOutline,
      label: t('add.visit'),
      choice: { kind: 'card', category: 'visit_candidate' },
    },
    {
      key: 'etc',
      icon: ellipsisVertical,
      label: t('add.etc'),
      choice: { kind: 'card', category: 'etc' },
    },
    {
      key: 'voucher',
      icon: documentTextOutline,
      label: t('add.voucher'),
      choice: { kind: 'card', category: 'schedule', voucher: true },
    },
  ]
  return (
    <Sheet open={open} onClose={onClose} title={t('add.title')}>
      <ul className="-mx-4 -my-5 divide-y divide-line" data-testid="add-menu">
        {items.map((i) => (
          <li key={i.key}>
            <ActionItem
              icon={i.icon}
              label={i.label}
              testId={`add-${i.key}`}
              onClick={() => onChoose(i.choice)}
            />
          </li>
        ))}
      </ul>
    </Sheet>
  )
}
