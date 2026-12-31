import { useTranslation } from 'react-i18next'
import { Icon } from '@/components/Icon'
import { googleDirectionsUrl, type MapsPlace, type MapsTravelMode } from '@/lib/mapsUrl'

interface Props {
  origin: MapsPlace
  destination: MapsPlace
  travelmode?: MapsTravelMode
  className?: string
  testId?: string
}

/** Google 지도 앱(없으면 브라우저)의 길찾기를 연다. */
export function GoogleTransitLink({
  origin,
  destination,
  travelmode = 'transit',
  className = '',
  testId,
}: Props) {
  const { t } = useTranslation()
  const href = googleDirectionsUrl(origin, destination, travelmode)
  if (!href) return null
  return (
    <a
      href={href}
      target="_blank"
      rel="noreferrer"
      data-testid={testId}
      className={`inline-flex min-h-8 items-center gap-2 rounded-input bg-bg-weak px-3 text-sub font-medium text-text hover:bg-bg-soft ${className}`}
    >
      <span>{t('transit.openGoogleMaps')}</span>
      <Icon name="external-link" size={16} />
    </a>
  )
}
