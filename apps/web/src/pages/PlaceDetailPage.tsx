import { useTranslation } from 'react-i18next'
import { Link, useParams } from 'react-router'
import { HeaderPortal } from '@/components/HeaderSlots'
import { Icon } from '@/components/Icon'
import { PlaceDetail } from '@/features/places/detail/PlaceDetail'

/** 장소 상세. 넓은 화면에는 위쪽 막대의 뒤로 버튼이 없어 목록으로 가는 링크를 둔다 */
export function PlaceDetailPage() {
  const { t } = useTranslation()
  const { placeId = '' } = useParams()
  return (
    <div className="mx-auto w-full max-w-[720px] py-2 lg:py-6" data-testid="place-detail-page">
      <HeaderPortal slot="title">{t('places.detail')}</HeaderPortal>
      <Link
        to="/places"
        className="mx-4 hidden min-h-12 w-fit items-center gap-1 text-sub font-semibold text-brand-text lg:flex"
      >
        <Icon name="chevron-left" size={20} />
        {t('places.title')}
      </Link>
      <PlaceDetail key={placeId} id={placeId} heading="h1" />
    </div>
  )
}
