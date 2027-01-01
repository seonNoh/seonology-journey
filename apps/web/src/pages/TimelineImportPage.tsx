import { useTranslation } from 'react-i18next'
import { HeaderPortal } from '@/components/HeaderSlots'
import { TimelineImport } from '@/features/places/TimelineImport/TimelineImport'

/** 지난 기록 가져오기 */
export function TimelineImportPage() {
  const { t } = useTranslation()
  return (
    <div
      className="mx-auto flex w-full max-w-[720px] flex-col gap-6 px-4 py-6 lg:px-8"
      data-testid="timeline-import-page"
    >
      <HeaderPortal slot="title">{t('timeline.title')}</HeaderPortal>
      <h1 className="text-title-lg max-lg:sr-only">{t('timeline.title')}</h1>
      <TimelineImport />
    </div>
  )
}
