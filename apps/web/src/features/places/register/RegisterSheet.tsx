import { useId, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { usePlaceMutations, usePlaceResolve, useWishMutations } from '@/api/places'
import type { PlaceCandidate, SavedPlace, SavedPlaceCreateRequest } from '@/api/types'
import { uuid7 } from '@/api/uuid7'
import { ListRow } from '@/components/ListRow'
import { Sheet } from '@/components/Sheet'
import { useToast } from '@/components/Toast'
import { Button, ErrorNotice, Field, Input } from '@/components/ui'
import { Segmented } from '@/features/ledger/Segmented'
import { errorText } from '@/hooks/useErrorReporter'
import { GoogleAttribution } from '../Attribution'
import { localName, placeMeta } from '../placeMeta'
import { ConfirmPlace } from './ConfirmPlace'
import { countryAt, firstLink, resolveBody, typedName } from './draft'

const MAX_CANDIDATES = 3

type Target = 'wish' | 'visit'

/**
 * 장소 등록. 링크, 글, 이름, 전화번호를 한 칸에서 받아 후보를 3곳까지 보인다.
 * 우리 자료에 있는 곳은 누르면 바로 저장하고, 없는 곳은 이름과 핀을 확인한 뒤 저장한다.
 * 화면 캡처는 올릴 경로가 생길 때까지 받지 않는다.
 */
export function RegisterSheet({
  onClose,
  onDone,
}: {
  onClose: () => void
  /** `visited`이면 이어서 방문을 기록한다 */
  onDone: (placeId: string, visited: boolean) => void
}) {
  const { t, i18n } = useTranslation()
  const { notify } = useToast()
  const inputId = useId()
  const resolve = usePlaceResolve()
  const { create } = usePlaceMutations()
  const wishes = useWishMutations()
  const [text, setText] = useState('')
  const [target, setTarget] = useState<Target>('wish')
  /** 찾은 입력. 그 뒤에 고친 글자를 이름이나 원문 주소로 쓰지 않는다 */
  const [asked, setAsked] = useState('')
  const [confirming, setConfirming] = useState<{ candidate: PlaceCandidate | null } | null>(null)
  /** 장소는 저장했고 찜만 실패했으면 다시 누를 때 찜만 보낸다 */
  const saved = useRef<{ key: string; place: SavedPlace } | null>(null)
  const busy = create.isPending || wishes.create.isPending

  const find = async () => {
    const q = text.trim()
    if (!q || resolve.isPending) return
    setAsked(q)
    await resolve.mutateAsync(resolveBody(q)).catch(() => {
      /* 아래에 오류를 보인다 */
    })
  }

  const save = async (body: SavedPlaceCreateRequest) => {
    const key = body.catalog_id ?? body.id
    try {
      const place =
        saved.current?.key === key ? saved.current.place : await create.mutateAsync(body)
      saved.current = { key, place }
      if (target === 'wish' && !place.wished)
        await wishes.create.mutateAsync({
          id: uuid7(),
          place_id: place.id,
          source_url: firstLink(asked),
        })
      notify(
        t(target === 'wish' ? 'places.register.savedWish' : 'places.register.savedPlace'),
        'ok',
      )
      onDone(place.id, target === 'visit')
    } catch (e) {
      notify(errorText(t, e), 'error')
    }
  }

  const pick = (c: PlaceCandidate) => {
    if (busy) return
    // 좌표와 분류가 없으면 저장할 본문을 만들 수 없다
    if (c.catalog_id && c.geom && c.category)
      void save({
        id: uuid7(),
        catalog_id: c.catalog_id,
        name: c.name.original,
        category: c.category,
        geom: c.geom,
        country_code: countryAt(c.geom),
      })
    else setConfirming({ candidate: c })
  }

  const found = (resolve.data ?? []).slice(0, MAX_CANDIDATES)
  const ours = found.filter((c) => c.catalog_id)
  const outside = found.filter((c) => !c.catalog_id)
  const row = (c: PlaceCandidate, i: number) => (
    <li key={c.catalog_id ?? c.google_place_id ?? i}>
      <ListRow
        icon={placeMeta(c.category ?? 'other').icon}
        title={localName(c.name, i18n.language)}
        subtitle={
          [c.category ? t(`places.category.${c.category}`) : null, c.address]
            .filter(Boolean)
            .join(' · ') || undefined
        }
        trailing={
          c.catalog_id ? undefined : (
            <span className="text-sub text-muted">{t('places.register.needsPin')}</span>
          )
        }
        onClick={() => pick(c)}
        testId="candidate"
      />
    </li>
  )

  return (
    <Sheet
      open
      title={t(confirming ? 'places.register.confirmTitle' : 'places.add')}
      onClose={onClose}
      dirty={confirming !== null}
    >
      {confirming ? (
        <div className="flex flex-col gap-4">
          <Button
            size="sm"
            className="self-start"
            onClick={() => setConfirming(null)}
            data-testid="confirm-back"
          >
            {t('common.back')}
          </Button>
          <ConfirmPlace
            candidate={confirming.candidate}
            name={typedName(asked)}
            busy={busy}
            onSave={(body) => void save(body)}
          />
        </div>
      ) : (
        <div className="flex flex-col gap-5" data-testid="register-place">
          <form
            onSubmit={(e) => {
              e.preventDefault()
              void find()
            }}
          >
            <Field label={t('places.register.input')} htmlFor={inputId}>
              <div className="flex gap-2">
                <Input
                  id={inputId}
                  value={text}
                  placeholder={t('places.register.placeholder')}
                  onChange={(e) => setText(e.target.value)}
                  autoComplete="off"
                  data-testid="register-input"
                />
                <Button
                  type="submit"
                  variant="primary"
                  disabled={!text.trim() || resolve.isPending}
                  data-testid="register-find"
                >
                  {t(resolve.isPending ? 'common.searching' : 'places.register.find')}
                </Button>
              </div>
            </Field>
          </form>
          <div className="flex flex-col gap-1">
            <p className="text-sub font-medium text-text-sub">{t('places.register.list')}</p>
            <Segmented
              label={t('places.register.list')}
              value={target}
              options={[
                { key: 'wish', label: t('places.status.wished') },
                { key: 'visit', label: t('places.status.visited') },
              ]}
              onChange={setTarget}
              testId="register-target"
            />
          </div>
          {resolve.isError ? <ErrorNotice text={errorText(t, resolve.error)} /> : null}
          {ours.length > 0 ? (
            <ul
              aria-label={t('places.register.candidates')}
              aria-busy={busy}
              className="overflow-hidden rounded-button border border-line"
            >
              {ours.map(row)}
            </ul>
          ) : null}
          {outside.length > 0 ? (
            <section
              aria-label={t('places.register.candidates')}
              className="overflow-hidden rounded-button border border-line"
              data-testid="outside-candidates"
            >
              <ul>{outside.map(row)}</ul>
              {outside.some((c) => c.google_place_id) ? (
                <p className="px-4 pb-3">
                  <GoogleAttribution />
                </p>
              ) : null}
            </section>
          ) : null}
          {resolve.isSuccess && found.length === 0 ? (
            <p role="status" className="text-body text-muted">
              {t('places.register.none')}
            </p>
          ) : null}
          {resolve.isSuccess || resolve.isError ? (
            <Button
              className="self-start"
              onClick={() => setConfirming({ candidate: null })}
              data-testid="register-manual"
            >
              {t('places.register.manual')}
            </Button>
          ) : null}
        </div>
      )}
    </Sheet>
  )
}
