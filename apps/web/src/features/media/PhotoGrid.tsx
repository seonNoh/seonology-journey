import type { MediaItem } from '@/api/types'
import { PhotoTile } from './grid/PhotoTile'
import { useLongPress } from './grid/useLongPress'

/** 여러 장 선택. `ids`가 null이면 선택을 시작하지 않은 상태이다 */
export interface PhotoSelection {
  ids: ReadonlySet<string> | null
  onToggle: (m: MediaItem) => void
}

interface Props {
  items: MediaItem[]
  onOpen: (m: MediaItem) => void
  cardTitle: (m: MediaItem) => string | undefined
  tz: string
  /** 넘기면 길게 눌러 선택을 시작할 수 있다 */
  selection?: PhotoSelection
}

/** 촘촘한 사진 격자: 간격 2, 휴대폰 3열. 촬영 시각과 연결한 카드는 크게 보기와 화면 읽기로 알린다 */
export function PhotoGrid({ items, onOpen, cardTitle, tz, selection }: Props) {
  const press = useLongPress(
    selection &&
      ((id) => {
        const m = items.find((x) => x.id === id)
        if (m && !selection.ids?.has(id)) selection.onToggle(m)
      }),
  )
  return (
    <ul
      className="grid grid-cols-3 gap-0.5 sm:grid-cols-4 lg:grid-cols-6"
      data-testid="photo-grid"
      {...press}
    >
      {items.map((m) => (
        <PhotoTile
          key={m.id}
          item={m}
          onOpen={onOpen}
          title={cardTitle(m)}
          tz={tz}
          selecting={!!selection?.ids}
          selected={selection?.ids?.has(m.id)}
          onToggle={selection?.onToggle}
        />
      ))}
    </ul>
  )
}
