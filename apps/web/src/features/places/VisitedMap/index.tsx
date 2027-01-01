import { useEffect, useMemo, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router'
import { useVisitedAreas } from '@/api/places'
import { Chip } from '@/components/Chip'
import { ErrorNotice, Field, Select, Skeleton } from '@/components/ui'
import { errorText } from '@/hooks/useErrorReporter'
import { localName } from '../placeMeta'
import { AreaDetail } from './AreaDetail'
import { AreaList, Swatch } from './AreaList'
import { AreaMap } from './AreaMap'
import { ALL, nationwideOrder, PREFECTURES, visitsByPrefecture } from './areaModel'
import { isUnassigned, JAPAN_BOX, KOREA_GAP, mainBox, pad } from './topo'
import { useBoundaries } from './useBoundaries'

const COUNTRIES = ['JP', 'KR'] as const

/**
 * 다녀온 시·군·구 지도. 주소는 `?country=JP|KR&pref=01~47|all&area=<지역 코드>`이다.
 * Journey의 방문과 공공 경계 자료만 쓰고 Google 지도와 Google 좌표는 불러오지 않는다.
 */
export function VisitedMap() {
  const { t, i18n } = useTranslation()
  const [params, setParams] = useSearchParams()
  const country = params.get('country') === 'KR' ? 'KR' : 'JP'
  const query = useVisitedAreas(country)
  const settled = query.isSuccess || query.isError

  const areas = useMemo(
    () => (query.data?.areas ?? []).filter((a) => !isUnassigned(a.code)),
    [query.data],
  )
  const visited = useMemo(() => new Map(areas.map((a) => [a.code, a])), [areas])
  const byPrefecture = useMemo(() => visitsByPrefecture(areas), [areas])

  const areaParam = params.get('area')
  const selected =
    areaParam && !isUnassigned(areaParam) && areaParam.startsWith('KR-') === (country === 'KR')
      ? areaParam
      : null

  /** 주소, 고른 지역, 방문이 가장 많은 곳의 순서로 정한다. 방문을 읽기 전에는 null이다 */
  const pref = useMemo(() => {
    if (country === 'KR') return null
    const known = (p: string | null | undefined) => p && PREFECTURES.includes(p)
    const asked = params.get('pref')
    if (asked === ALL || known(asked)) return asked
    const ofArea = selected?.slice(0, 2)
    if (known(ofArea)) return ofArea!
    return settled ? (byPrefecture.keys().next().value ?? PREFECTURES[0]) : null
  }, [country, params, selected, settled, byPrefecture])

  const files = useMemo(() => {
    if (country === 'KR') return ['kr']
    if (pref !== ALL) return pref ? [`jp-${pref}`] : []
    return settled ? nationwideOrder([...byPrefecture.keys()]).map((p) => `jp-${p}`) : []
  }, [country, pref, settled, byPrefecture])
  const { layers, loaded, failed, retry } = useBoundaries(files)

  const regions = useMemo(() => layers.flatMap((l) => l ?? []), [layers])
  const nationwide = pref === ALL
  const frame = useMemo(() => {
    if (nationwide) return JAPAN_BOX
    if (!regions.length) return null
    return pad(country === 'KR' ? mainBox(regions, KOREA_GAP) : mainBox(regions))
  }, [country, nationwide, regions])
  const shown = pref && !nationwide ? areas.filter((a) => a.code.startsWith(pref)) : areas
  const unvisited = useMemo(
    () =>
      nationwide || !query.data ? [] : regions.filter((r) => !r.unassigned && !visited.has(r.code)),
    [nationwide, query.data, regions, visited],
  )

  /** 일본은 화면 언어의 이름, 한국은 저장된 원어 이름을 쓴다 */
  const prefectureName = (code: string, original: string) =>
    country === 'JP' ? t(`areas.pref.${code.slice(0, 2)}`) : original

  const update = (next: Record<string, string | null>) =>
    setParams(
      (cur) => {
        const p = new URLSearchParams(cur)
        for (const [k, v] of Object.entries(next)) {
          if (v === null) p.delete(k)
          else p.set(k, v)
        }
        return p
      },
      { replace: true },
    )

  const list = useRef<HTMLDivElement>(null)
  const heading = useRef<HTMLHeadingElement>(null)
  const fromList = useRef(false)
  const selectedRegion = regions.find((r) => r.code === selected)
  const selectedArea = selected ? visited.get(selected) : undefined
  const selectedName = selectedArea
    ? localName(selectedArea.name, i18n.language)
    : selectedRegion?.name

  // 목록에서 고르면 상세로 초점을 옮긴다. 좁은 화면에서는 상세가 목록보다 위에 있어 보이지 않는다
  useEffect(() => {
    if (!selected || !fromList.current) return
    fromList.current = false
    heading.current?.focus()
  }, [selected])

  const close = () => {
    const row = list.current?.querySelector<HTMLElement>(`[data-area-code="${selected}"] button`)
    update({ area: null })
    row?.focus()
  }

  const progress = query.data
    ? t('areas.progress', {
        visited: query.data.visited,
        total: query.data.total.toLocaleString(i18n.language),
        percent: new Intl.NumberFormat(i18n.language, {
          style: 'percent',
          maximumFractionDigits: 1,
        }).format(query.data.total ? query.data.visited / query.data.total : 0),
      })
    : null

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-end justify-between gap-x-6 gap-y-2">
        <div className="flex gap-2" role="group" aria-label={t('areas.country')}>
          {COUNTRIES.map((c) => (
            <Chip
              key={c}
              selected={c === country}
              data-testid={`area-country-${c}`}
              onClick={() => update({ country: c, pref: null, area: null })}
            >
              {t(`country.${c}`)}
            </Chip>
          ))}
        </div>
        {progress ? (
          <p className="text-body tabular-nums" data-testid="area-progress">
            {progress}
          </p>
        ) : null}
      </div>

      {query.isError ? (
        <ErrorNotice
          text={errorText(t, query.error)}
          onRetry={() => void query.refetch()}
          retryLabel={t('common.retry')}
        />
      ) : null}

      <div className="grid gap-4 sm:grid-cols-[minmax(0,360px)_minmax(0,1fr)] lg:gap-6">
        <div className="flex min-w-0 flex-col gap-3 sm:col-start-2 sm:row-start-1">
          {country === 'JP' ? (
            <Field label={t('areas.prefecture')} htmlFor="area-pref">
              <Select
                id="area-pref"
                data-testid="area-pref"
                value={pref ?? ''}
                onChange={(e) => update({ pref: e.target.value, area: null })}
              >
                {pref ? null : <option value="">{t('common.loading')}</option>}
                <option value={ALL}>{t('areas.nationwide')}</option>
                {PREFECTURES.map((p) => (
                  <option key={p} value={p}>
                    {byPrefecture.has(p)
                      ? t('areas.prefOption', {
                          name: t(`areas.pref.${p}`),
                          n: byPrefecture.get(p),
                        })
                      : t(`areas.pref.${p}`)}
                  </option>
                ))}
              </Select>
            </Field>
          ) : null}

          {failed ? (
            <ErrorNotice
              text={t('areas.boundaryFailed')}
              onRetry={retry}
              retryLabel={t('common.retry')}
            />
          ) : null}
          {frame && loaded ? (
            <AreaMap
              key={`${country}-${pref}`}
              layers={layers}
              visited={visited}
              frame={frame}
              selected={selected}
              onSelect={(code) => update({ area: code })}
              label={t('areas.mapLabel')}
            />
          ) : failed ? null : (
            <div role="status" aria-label={t('common.loading')}>
              <Skeleton className="h-[52dvh] sm:h-[64dvh]" />
            </div>
          )}
          {nationwide && files.length > 0 && loaded + failed < files.length ? (
            <p role="status" className="text-sub text-muted" data-testid="area-loading">
              {t('areas.loadingBoundaries', { n: loaded, total: files.length })}
            </p>
          ) : null}
          <ul
            className="flex flex-wrap gap-x-4 gap-y-2 text-sub text-text-sub"
            aria-label={t('areas.legend')}
          >
            {([1, 2, 3] as const).map((level) => (
              <li key={level} className="flex items-center gap-2">
                <Swatch level={level} />
                {t(`areas.level.${level}`)}
              </li>
            ))}
          </ul>

          {selected && selectedName ? (
            <AreaDetail
              code={selected}
              name={selectedName}
              prefecture={prefectureName(
                selected,
                selectedArea?.prefecture ?? selectedRegion?.prefecture ?? '',
              )}
              area={selectedArea}
              headingRef={heading}
              onClose={close}
            />
          ) : null}
        </div>

        <section
          ref={list}
          aria-labelledby="area-list-title"
          className="min-w-0 sm:col-start-1 sm:row-start-1"
        >
          <h2 id="area-list-title" className="px-4 py-2 text-title">
            {t('areas.list')}
          </h2>
          {query.data ? (
            <AreaList
              key={`${country}-${pref}`}
              areas={shown}
              unvisited={unvisited}
              selected={selected}
              onSelect={(code) => {
                fromList.current = code !== selected
                if (code === selected) heading.current?.focus()
                else update({ area: code })
              }}
              prefectureName={prefectureName}
            />
          ) : query.isError ? null : (
            <div
              className="flex flex-col gap-2 px-4"
              role="status"
              aria-label={t('common.loading')}
            >
              <Skeleton className="h-16" />
              <Skeleton className="h-16" />
              <Skeleton className="h-16" />
            </div>
          )}
        </section>
      </div>
    </div>
  )
}
