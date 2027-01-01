import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { usePlaceMutations } from '@/api/places'
import type { SavedPlace } from '@/api/types'
import { Badge, Button, Textarea } from '@/components/ui'
import { usePlaceReport } from './usePlaceReport'

/** 메모의 버전. 아직 메모가 없는 장소에는 버전을 보내지 않는다 */
export const profileVersion = (place: Pick<SavedPlace, 'profile_version'>) =>
  place.profile_version ? { profile_version: place.profile_version } : {}

/** 메모와 태그. 쓰는 동안 저장된 메모가 바뀌면 두 글을 보고 고른다 */
export function MemoPanel({ place }: { place: SavedPlace }) {
  const { t } = useTranslation()
  const report = usePlaceReport(place.id)
  const { patch } = usePlaceMutations()
  const saved = place.memo ?? ''
  /** base는 내가 보고 고치기 시작한 메모이다 */
  const [draft, setDraft] = useState<{ text: string; base: string } | null>(null)
  const clash = draft !== null && draft.base !== saved && draft.text !== saved

  const save = async () => {
    if (!draft) return
    try {
      await patch.mutateAsync({
        id: place.id,
        body: { ...profileVersion(place), memo: draft.text.trim() || null },
      })
      setDraft(null)
    } catch (e) {
      report(e)
    }
  }

  return (
    <div className="flex flex-col gap-3" data-testid="place-memo">
      {place.tags.length > 0 ? (
        <ul className="flex flex-wrap gap-2">
          {place.tags.map((tag) => (
            <li key={tag}>
              <Badge>{tag}</Badge>
            </li>
          ))}
        </ul>
      ) : null}
      {draft ? (
        <>
          {clash ? (
            <div
              role="alert"
              className="flex flex-col gap-3 rounded-button border border-line bg-bg-weak p-4"
              data-testid="memo-clash"
            >
              <p className="text-sub font-semibold">{t('places.memo.clash')}</p>
              {(
                [
                  ['theirs', saved],
                  ['mine', draft.text],
                ] as const
              ).map(([key, text]) => (
                <div key={key}>
                  <p className="text-caption text-muted">{t(`places.memo.${key}`)}</p>
                  <p className="whitespace-pre-wrap text-body">{text || t('places.memo.none')}</p>
                </div>
              ))}
              <div className="flex flex-wrap gap-2">
                <Button
                  onClick={() => setDraft({ text: saved, base: saved })}
                  data-testid="memo-use-theirs"
                >
                  {t('places.memo.useTheirs')}
                </Button>
                <Button
                  onClick={() => setDraft({ ...draft, base: saved })}
                  data-testid="memo-use-mine"
                >
                  {t('places.memo.useMine')}
                </Button>
              </div>
            </div>
          ) : null}
          <Textarea
            rows={4}
            autoFocus
            aria-label={t('places.tab.memo')}
            value={draft.text}
            onChange={(e) => setDraft({ ...draft, text: e.target.value })}
            data-testid="memo-input"
          />
          <div className="flex gap-2">
            <Button
              variant="primary"
              disabled={clash || patch.isPending}
              onClick={() => void save()}
              data-testid="memo-save"
            >
              {t('common.save')}
            </Button>
            <Button onClick={() => setDraft(null)}>{t('common.cancel')}</Button>
          </div>
        </>
      ) : (
        <>
          <p
            className={`whitespace-pre-wrap text-body ${saved ? '' : 'text-muted'}`}
            data-testid="memo-text"
          >
            {saved || t('places.memo.empty')}
          </p>
          <Button
            className="self-start"
            onClick={() => setDraft({ text: saved, base: saved })}
            data-testid="memo-edit"
          >
            {t(saved ? 'places.memo.edit' : 'places.memo.add')}
          </Button>
        </>
      )}
    </div>
  )
}
