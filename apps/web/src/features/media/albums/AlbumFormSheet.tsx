import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useTrips } from '@/api/trips'
import type { Album } from '@/api/types'
import { uuid7 } from '@/api/uuid7'
import { Sheet } from '@/components/Sheet'
import { Button, Field, Input, Select } from '@/components/ui'
import { useAlbumActions } from './useAlbumActions'

interface Props {
  /** 있으면 이름을 바꾸고, 없으면 새로 만든다 */
  album?: Album
  tripId?: string
  /** 새 앨범에 넣을 사진 */
  mediaIds?: string[]
  onClose: () => void
  onDone: (album: Album) => void
}

/** 앨범을 만들거나 이름을 바꾸는 시트. 열 때마다 새로 그린다 */
export function AlbumFormSheet({ album, tripId, mediaIds, onClose, onDone }: Props) {
  const { t } = useTranslation()
  const trips = useTrips()
  const { create, edit, busy } = useAlbumActions()
  // 저장을 다시 눌러도 앨범이 두 개 생기지 않게 한다
  const [id] = useState(() => uuid7())
  const [title, setTitle] = useState(album?.title ?? '')
  const [trip, setTrip] = useState(tripId ?? '')
  const name = title.trim()

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (!name || busy) return
    const saved = album
      ? await edit(album, { title: name })
      : await create({ id, title: name, trip_id: trip || null, media_ids: mediaIds })
    if (saved) onDone(saved)
  }

  return (
    <Sheet
      open
      onClose={onClose}
      title={t(album ? 'albums.rename' : 'albums.create')}
      dirty={name !== (album?.title ?? '')}
      footer={
        <>
          <span className="flex-1" />
          <Button onClick={onClose}>{t('common.cancel')}</Button>
          <Button
            variant="primary"
            type="submit"
            form="album-form"
            disabled={!name || busy}
            data-testid="album-save"
          >
            {t('albums.save')}
          </Button>
        </>
      }
    >
      <form id="album-form" className="flex flex-col gap-4" onSubmit={(e) => void submit(e)}>
        <Field label={t('albums.name')} htmlFor="album-title">
          <Input
            id="album-title"
            value={title}
            onChange={(e) => setTitle(e.target.value)}
            autoComplete="off"
            data-testid="album-title-input"
          />
        </Field>
        {album ? null : (
          <Field label={t('albums.trip')} htmlFor="album-trip">
            <Select
              id="album-trip"
              value={trip}
              onChange={(e) => setTrip(e.target.value)}
              data-testid="album-trip"
            >
              <option value="">{t('albums.noTrip')}</option>
              {trips.data?.map((x) => (
                <option key={x.id} value={x.id}>
                  {x.title}
                </option>
              ))}
            </Select>
          </Field>
        )}
      </form>
    </Sheet>
  )
}
