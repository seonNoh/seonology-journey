import { useTranslation } from 'react-i18next'
import { useWishMutations } from '@/api/places'
import type { WishPlace } from '@/api/types'
import { uuid7 } from '@/api/uuid7'
import { Icon } from '@/components/Icon'
import { Button } from '@/components/ui'
import { webUrl } from './text'
import type { People } from './usePeople'
import { usePlaceReport } from './usePlaceReport'

/** 찜 버튼. 내가 찜한 곳은 해제하고, 상대가 찜한 곳에는 나도 가고 싶은지 표시한다 */
export function WishButton({
  placeId,
  wish,
  people,
}: {
  placeId: string
  wish: WishPlace | null | undefined
  people: People
}) {
  const { t } = useTranslation()
  const report = usePlaceReport(placeId)
  const { create, patch, remove } = useWishMutations()
  const busy = create.isPending || patch.isPending || remove.isPending
  const mine = !!wish && wish.added_by === people.mySub
  const liked = !!wish && !!people.mySub && wish.liked_by.includes(people.mySub)
  const on = mine || liked
  const onError = { onError: report }
  const press = () => {
    if (!wish) create.mutate({ id: uuid7(), place_id: placeId }, onError)
    else if (mine) remove.mutate(wish, onError)
    else patch.mutate({ id: wish.id, body: { version: wish.version, liked: !liked } }, onError)
  }
  return (
    <Button
      aria-pressed={on}
      // 누가 찜했는지 알기 전에는 해제와 표시를 구분할 수 없다
      disabled={busy || !people.mySub}
      onClick={press}
      data-testid="place-wish"
    >
      <Icon name={on ? 'heart-filled' : 'heart'} size={20} />
      {t(
        !wish
          ? 'places.action.wish'
          : mine
            ? 'places.action.unwish'
            : liked
              ? 'places.action.unlike'
              : 'places.action.like',
      )}
    </Button>
  )
}

/** 누가 왜 찜했는지 */
export function WishNote({ wish, people }: { wish: WishPlace; people: People }) {
  const { t } = useTranslation()
  const source = webUrl(wish.source_url)
  return (
    <div className="flex flex-col gap-1 text-sub" data-testid="wish-note">
      <p>
        {wish.liked_by.length > 1
          ? t('places.wish.bothLiked')
          : t('places.wish.by', { name: people.nameOf(wish.added_by) })}
        {wish.reason ? <span className="text-muted"> · {wish.reason}</span> : null}
      </p>
      {source ? (
        <a
          href={source.href}
          target="_blank"
          rel="noopener noreferrer"
          className="inline-flex min-h-12 items-center gap-1 self-start font-semibold text-brand-text"
        >
          {t('places.wish.source')}
          <Icon name="external-link" size={16} />
        </a>
      ) : null}
    </div>
  )
}
