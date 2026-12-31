import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api, unwrap } from '@/api/client'
import type { CountryCode, Station } from '@/api/types'
import { Field, Input } from '@/components/ui'

interface Props {
  id: string
  label: string
  country: CountryCode
  value: Station | null
  onChange: (s: Station | null) => void
}

/** 역·정류장 자동완성(`/integrations/transit/stations`) */
export function StationField({ id, label, country, value, onChange }: Props) {
  const { t } = useTranslation()
  const [q, setQ] = useState('')
  const [items, setItems] = useState<Station[]>([])
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    const term = q.trim()
    if (!term || value?.name === term) {
      setItems([])
      return
    }
    let alive = true
    const timer = window.setTimeout(async () => {
      setBusy(true)
      try {
        const page = await unwrap(
          api.GET('/api/v1/integrations/transit/stations', {
            params: { query: { q: term, country, limit: 6 } },
          }),
        )
        if (alive) setItems(page.items)
      } catch {
        if (alive) setItems([])
      } finally {
        if (alive) setBusy(false)
      }
    }, 250)
    return () => {
      alive = false
      window.clearTimeout(timer)
    }
  }, [q, country, value?.name])

  return (
    <Field label={label} htmlFor={id}>
      <div className="relative">
        <Input
          id={id}
          data-testid={id}
          autoComplete="off"
          value={value ? value.name : q}
          onChange={(e) => {
            onChange(null)
            setQ(e.target.value)
          }}
          placeholder={t('transit.stationPlaceholder')}
        />
        {items.length > 0 && !value ? (
          <ul
            className="absolute inset-x-0 top-full z-10 mt-1 overflow-hidden rounded-input border border-line bg-bg-raised"
            role="listbox"
          >
            {items.map((s) => (
              <li key={`${s.provider}:${s.id}`} role="option" aria-selected={false}>
                <button
                  type="button"
                  data-testid="station-option"
                  className="block w-full px-4 py-2 text-left hover:bg-bg-weak"
                  onClick={() => {
                    onChange(s)
                    setQ(s.name)
                    setItems([])
                  }}
                >
                  <span className="text-body font-medium">{s.name}</span>
                  {s.name_local ? (
                    <span className="ml-2 text-sub text-muted">{s.name_local}</span>
                  ) : null}
                </button>
              </li>
            ))}
          </ul>
        ) : null}
        {busy ? <span className="sr-only">{t('common.searching')}</span> : null}
      </div>
    </Field>
  )
}
