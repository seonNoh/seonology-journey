import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router'
import { HeaderPortal } from '@/components/HeaderSlots'
import { Icon } from '@/components/Icon'
import { Tabs } from '@/components/Tabs'
import { KINDS, type Kind } from '@/features/discover/model'
import { NearbyView } from '@/features/discover/NearbyView'
import { RevisitView } from '@/features/discover/RevisitView'
import { useNearbySearch } from '@/features/discover/useNearbySearch'
import { WeekendView } from '@/features/discover/WeekendView'

const PANEL = 'discover-panel'

/** 추천. `?kind=nearby|weekend|revisit`. 좌표는 주소에 넣지 않는다 */
export function DiscoverPage() {
  const { t } = useTranslation()
  const [params, setParams] = useSearchParams()
  const asked = params.get('kind')
  const kind: Kind = KINDS.find((k) => k === asked) ?? 'nearby'
  // 다른 탭에 다녀와도 찾은 결과가 남도록 화면에서 갖고 있는다
  const nearby = useNearbySearch()
  return (
    <div
      className="mx-auto flex max-w-page flex-col gap-6 px-4 py-6 lg:px-8"
      data-testid="discover-page"
    >
      <HeaderPortal slot="title">{t('discover.title')}</HeaderPortal>
      <div className="flex flex-col gap-1 max-lg:sr-only">
        <Link
          to="/places"
          className="flex min-h-12 items-center gap-1 self-start text-sub font-semibold text-brand-text max-lg:hidden"
        >
          <Icon name="chevron-left" size={20} />
          {t('places.title')}
        </Link>
        <h1 className="text-title-lg">{t('discover.title')}</h1>
      </div>
      <Tabs
        label={t('discover.kinds')}
        value={kind}
        onChange={(next) => setParams({ kind: next }, { replace: true })}
        items={KINDS.map((key) => ({
          key,
          label: t(`discover.kind.${key}`),
          testId: `kind-${key}`,
          panelId: PANEL,
        }))}
      />
      <div role="tabpanel" id={PANEL} aria-label={t(`discover.kind.${kind}`)}>
        {kind === 'nearby' ? (
          <NearbyView search={nearby} />
        ) : kind === 'weekend' ? (
          <WeekendView />
        ) : (
          <RevisitView />
        )}
      </div>
    </div>
  )
}
