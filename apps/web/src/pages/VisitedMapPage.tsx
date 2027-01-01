import { useTranslation } from 'react-i18next'
import { HeaderPortal } from '@/components/HeaderSlots'
import { VisitedMap } from '@/features/places/VisitedMap'

/** 다녀온 시·군·구 지도. `?country=&pref=&area=` */
export function VisitedMapPage() {
  const { t } = useTranslation()
  return (
    <div
      className="mx-auto flex max-w-page flex-col gap-4 px-4 py-6 lg:px-8"
      data-testid="visited-map-page"
    >
      <HeaderPortal slot="title">{t('areas.title')}</HeaderPortal>
      <h1 className="text-title-lg">{t('areas.title')}</h1>
      <VisitedMap />
    </div>
  )
}
