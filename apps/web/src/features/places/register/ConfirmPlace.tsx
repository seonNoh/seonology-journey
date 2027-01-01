import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type {
  Coordinates,
  CountryCode,
  PlaceCandidate,
  PlaceCategory,
  SavedPlaceCreateRequest,
} from '@/api/types'
import { uuid7 } from '@/api/uuid7'
import { Icon } from '@/components/Icon'
import { Button, Field, Input, Select } from '@/components/ui'
import { GoogleAttribution } from '../Attribution'
import { localName, PLACE_CATEGORIES } from '../placeMeta'
import { countryAt, googlePlaceUrl, roundPin } from './draft'
import { PinPicker } from './PinPicker'

const COUNTRIES: readonly CountryCode[] = ['JP', 'KR', 'OTHER']

/**
 * 우리 자료에 없는 장소의 이름과 핀을 사용자가 정한다.
 * Google에서 받은 이름과 주소는 저장할 수 없어 참고로만 보이고, 장소 번호만 함께 보낸다.
 */
export function ConfirmPlace({
  candidate,
  name: typed,
  busy,
  onSave,
}: {
  /** 없으면 직접 등록이다 */
  candidate: PlaceCandidate | null
  /** 사용자가 찾을 때 적은 이름 */
  name: string
  busy: boolean
  onSave: (body: SavedPlaceCreateRequest) => void
}) {
  const { t, i18n } = useTranslation()
  const fieldId = useId()
  const googleId = candidate?.google_place_id ?? null
  const start = candidate?.geom ?? null
  const [id] = useState(uuid7)
  const [name, setName] = useState(typed || (googleId ? '' : (candidate?.name.original ?? '')))
  const [category, setCategory] = useState<PlaceCategory | ''>(candidate?.category ?? '')
  const [pin, setPin] = useState<Coordinates | null>(start)
  const [pinOk, setPinOk] = useState(false)
  const [country, setCountry] = useState<CountryCode | null>(null)
  const shownCountry = country ?? (pin ? countryAt(pin) : 'JP')
  const ready = !!name.trim() && !!category && !!pin && pinOk && !busy
  const found = candidate ? localName(candidate.name, i18n.language) : ''

  return (
    <form
      className="flex flex-col gap-5"
      data-testid="confirm-place"
      onSubmit={(e) => {
        e.preventDefault()
        if (!ready || !category || !pin) return
        onSave({
          id,
          name: name.trim(),
          category,
          geom: roundPin(pin),
          country_code: shownCountry,
          google_place_id: googleId,
        })
      }}
    >
      {googleId ? (
        <section
          aria-label={t('places.register.found')}
          className="flex flex-col gap-1 rounded-button border border-line p-4"
          data-testid="google-reference"
        >
          <p className="text-body font-semibold">{found}</p>
          <a
            href={googlePlaceUrl(found, googleId)}
            target="_blank"
            rel="noopener noreferrer"
            className="inline-flex min-h-12 items-center gap-1 self-start text-sub font-semibold text-brand-text"
          >
            {t('places.google.open')}
            <Icon name="external-link" size={16} />
          </a>
          <GoogleAttribution />
        </section>
      ) : null}
      <Field
        label={t('places.register.name')}
        htmlFor={`${fieldId}-name`}
        hint={t('places.register.nameHint')}
      >
        <Input
          id={`${fieldId}-name`}
          value={name}
          onChange={(e) => setName(e.target.value)}
          data-testid="confirm-name"
        />
      </Field>
      <div className="grid grid-cols-2 gap-3">
        <Field label={t('places.categoryLabel')} htmlFor={`${fieldId}-category`}>
          <Select
            id={`${fieldId}-category`}
            value={category}
            onChange={(e) => setCategory(e.target.value as PlaceCategory)}
            data-testid="confirm-category"
          >
            <option value="" disabled>
              {t('places.register.pickCategory')}
            </option>
            {PLACE_CATEGORIES.map((c) => (
              <option key={c} value={c}>
                {t(`places.category.${c}`)}
              </option>
            ))}
          </Select>
        </Field>
        <Field label={t('places.register.country')} htmlFor={`${fieldId}-country`}>
          <Select
            id={`${fieldId}-country`}
            value={shownCountry}
            onChange={(e) => setCountry(e.target.value as CountryCode)}
            data-testid="confirm-country"
          >
            {COUNTRIES.map((c) => (
              <option key={c} value={c}>
                {t(`country.${c}`)}
              </option>
            ))}
          </Select>
        </Field>
      </div>
      <PinPicker
        start={start}
        onChange={(at) => {
          setPin(at)
          // 옮긴 핀은 다시 확인받는다
          setPinOk(false)
        }}
      />
      <label
        className={`flex min-h-12 items-center gap-3 text-body ${pin ? 'cursor-pointer' : 'opacity-40'}`}
      >
        <input
          type="checkbox"
          className="h-5 w-5 accent-brand"
          checked={pinOk}
          disabled={!pin}
          onChange={(e) => setPinOk(e.target.checked)}
          data-testid="confirm-pin"
        />
        {t('places.register.pinOk')}
      </label>
      <Button type="submit" variant="primary" block disabled={!ready} data-testid="confirm-save">
        {t('places.register.save')}
      </Button>
    </form>
  )
}
