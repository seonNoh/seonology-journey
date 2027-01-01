import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import type { GooglePhotoAuthor, SavedPlace } from '@/api/types'

/**
 * 외부 자료의 출처 문구를 한곳에 모은다. 회사와 서비스 이름은 번역하지 않는다.
 * 근거: Places API 정책, Hot Pepper 표시 안내, Open-Meteo 이용 조건(2027-01-01 확인)
 */

const HOTPEPPER_URL = 'http://webservice.recruit.co.jp/'
const OPEN_METEO_URL = 'https://open-meteo.com/'

const noteClass = 'text-caption text-muted'

function SourceLink({ href, children }: { href: string; children: ReactNode }) {
  return (
    <a href={href} target="_blank" rel="noopener noreferrer" className="underline">
      {children}
    </a>
  )
}

/**
 * Google 자료와 같은 구역의 위나 아래에 둔다. 번역, 줄바꿈, 대소문자 변경을 하지 않는다.
 * 글자색은 정책이 흰색, #1F1F1F, #5E5E5E로 정해 두어 디자인 값 대신 직접 쓴다.
 */
export function GoogleAttribution({ className = '' }: { className?: string }) {
  return (
    <span
      translate="no"
      data-testid="attribution-google"
      className={`whitespace-nowrap text-sub font-normal tracking-normal text-[#5e5e5e] [:root[data-theme=dark]_&]:text-[#ffffff] ${className}`}
    >
      Google Maps
    </span>
  )
}

/** Google 사진에는 작성자를 항상 함께 표시한다 */
export function GooglePhotoAuthors({ authors }: { authors: GooglePhotoAuthor[] }) {
  const { t } = useTranslation()
  if (authors.length === 0) return null
  // 이름마다 링크가 다르므로 문구의 앞부분만 쓴다
  const [before, after] = t('places.attribution.photo', { name: '\n' }).split('\n')
  return (
    <p className={noteClass} data-testid="attribution-photo">
      {before}
      {authors.map((a, i) => (
        <span key={`${a.name}-${i}`} translate="no">
          {i > 0 ? ', ' : null}
          {a.uri ? <SourceLink href={a.uri}>{a.name}</SourceLink> : a.name}
        </span>
      ))}
      {after}
    </p>
  )
}

/** Hot Pepper의 예산과 쉬는 날 옆에 둔다 */
export function HotPepperAttribution() {
  return (
    <p className={noteClass} translate="no" lang="ja" data-testid="attribution-hotpepper">
      Powered by <SourceLink href={HOTPEPPER_URL}>ホットペッパーグルメ Webサービス</SourceLink>
    </p>
  )
}

/** 날씨를 표시하는 곳마다 옆에 둔다 */
export function WeatherAttribution() {
  return (
    <p className={noteClass} translate="no" data-testid="attribution-weather">
      <SourceLink href={OPEN_METEO_URL}>Weather data by Open-Meteo.com</SourceLink>
    </p>
  )
}

const FIXED: Partial<Record<SavedPlace['source'], string>> = {
  overture: '© Overture Maps Foundation',
  osm: '© OpenStreetMap contributors',
}

/** 장소 정보 아래의 출처. 직접 등록한 장소는 서버가 준 문구가 있을 때만 보인다 */
export function PlaceAttribution({ place }: { place: Pick<SavedPlace, 'source' | 'attribution'> }) {
  const { t } = useTranslation()
  const { source } = place
  // 서버는 기관 이름을 원어로 보내므로 화면 언어의 문구를 먼저 쓴다. 일본어 화면에 한글이 남지 않는다
  const text =
    source === 'tourapi' || source === 'road_station'
      ? t(`places.attribution.${source}`)
      : place.attribution || FIXED[source]
  return text ? (
    <p className={noteClass} data-testid="attribution-place">
      {text}
    </p>
  ) : null
}
