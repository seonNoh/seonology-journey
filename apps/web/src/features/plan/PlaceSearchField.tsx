import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api, unwrap } from '@/api/client'
import type { CountryCode, Place } from '@/api/types'
import { Button, Input } from '@/components/ui'
import { errorText } from '@/hooks/useErrorReporter'

interface Props {
  country: CountryCode | undefined
  onPick: (p: Place) => void
}

/** 일반 장소 검색(`/integrations/places:search`) */
export function PlaceSearchField({ country, onPick }: Props) {
  const { t } = useTranslation()
  const [q, setQ] = useState('')
  const [busy, setBusy] = useState(false)
  const [items, setItems] = useState<Place[] | null>(null)
  const [error, setError] = useState<string | null>(null)

  const run = async () => {
    if (!q.trim()) return
    setBusy(true)
    setError(null)
    try {
      const page = await unwrap(
        api.GET('/api/v1/integrations/places:search', {
          params: { query: { q: q.trim(), country, limit: 8 } },
        }),
      )
      setItems(page.items)
    } catch (e) {
      setItems(null)
      setError(errorText(t, e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="flex flex-col gap-2" data-testid="place-search">
      <div className="flex gap-2">
        <Input
          value={q}
          onChange={(e) => setQ(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') {
              e.preventDefault()
              void run()
            }
          }}
          placeholder={t('place.placeholder')}
          aria-label={t('place.search')}
          data-testid="place-query"
        />
        <Button variant="outline" onClick={run} disabled={busy} data-testid="place-run">
          {t('common.search')}
        </Button>
      </div>
      {error ? (
        <p role="alert" className="text-sub text-danger">
          {error}
        </p>
      ) : null}
      {items && items.length === 0 ? (
        <p className="text-sub text-gray-80">{t('common.noResults')}</p>
      ) : null}
      {items?.length ? (
        <ul className="overflow-hidden rounded-md border border-line">
          {items.map((p) => (
            <li key={`${p.provider}:${p.id}`} className="border-b border-line last:border-b-0">
              <button
                type="button"
                data-testid="place-result"
                onClick={() => {
                  onPick(p)
                  setItems(null)
                  setQ('')
                }}
                className="block w-full px-4 py-2 text-left hover:bg-gray-05"
              >
                <span className="block text-body font-medium">{p.name}</span>
                <span className="block text-sub text-gray-80">
                  {[p.name_local, p.address].filter(Boolean).join(' · ')}
                </span>
              </button>
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  )
}
