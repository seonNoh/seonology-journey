import { useState } from 'react'
import {
  closestCenter,
  DndContext,
  DragOverlay,
  MouseSensor,
  TouchSensor,
  useDraggable,
  useDroppable,
  useSensor,
  useSensors,
} from '@dnd-kit/core'
import { useTranslation } from 'react-i18next'
import type { MediaItem } from '@/api/types'
import { Badge } from '@/components/ui'
import { formatDateTime } from '@/lib/format'
import { CheckMark, MediaThumb } from './MediaThumb'

interface Props {
  items: MediaItem[]
  coverId?: string | null
  editing: boolean
  selected: ReadonlySet<string>
  /** 저장하는 동안에는 끌 수 없다 */
  locked: boolean
  onOpen: (index: number) => void
  onToggle: (id: string) => void
  onMove: (id: string, target: string) => void
}

const CELL = 'relative block aspect-square w-full overflow-hidden bg-bg-weak'

/** 앨범의 사진 격자. 편집할 때는 눌러서 고르고 끌어서 옮긴다. 자판으로는 고른 뒤 앞으로와 뒤로 버튼을 쓴다 */
export function AlbumPhotos(props: Props) {
  const { items, locked, onMove } = props
  const [dragId, setDragId] = useState<string | null>(null)
  // 손가락으로 밀면 화면이 움직여야 하므로 길게 누른 뒤에만 끈다
  const sensors = useSensors(
    useSensor(MouseSensor, { activationConstraint: { distance: 6 } }),
    useSensor(TouchSensor, { activationConstraint: { delay: 250, tolerance: 8 } }),
  )
  const dragged = items.find((m) => m.id === dragId)
  return (
    <DndContext
      sensors={sensors}
      collisionDetection={closestCenter}
      onDragStart={(e) => setDragId(String(e.active.id))}
      onDragCancel={() => setDragId(null)}
      onDragEnd={(e) => {
        setDragId(null)
        if (!locked && e.over && e.over.id !== e.active.id)
          onMove(String(e.active.id), String(e.over.id))
      }}
    >
      <ul
        className="grid grid-cols-3 gap-0.5 lg:grid-cols-4 xl:grid-cols-5"
        data-testid="album-photos"
      >
        {items.map((m, i) => (
          <Cell key={m.id} media={m} index={i} {...props} />
        ))}
      </ul>
      <DragOverlay dropAnimation={null}>
        {dragged ? (
          <span className={`${CELL} elevation-float rounded-cell`}>
            <MediaThumb media={dragged} />
          </span>
        ) : null}
      </DragOverlay>
    </DndContext>
  )
}

function Cell({
  media: m,
  index,
  coverId,
  editing,
  selected,
  locked,
  onOpen,
  onToggle,
}: Props & { media: MediaItem; index: number }) {
  const { t } = useTranslation()
  const disabled = !editing || locked
  const drag = useDraggable({ id: m.id, disabled })
  const drop = useDroppable({ id: m.id, disabled })
  const video = m.media_type === 'video'
  const on = selected.has(m.id)
  const cover = m.id === coverId
  const label = [
    t(
      editing
        ? video
          ? 'albums.video'
          : 'albums.photo'
        : video
          ? 'albums.openVideo'
          : 'albums.openPhoto',
    ),
    t('albums.position', { n: index + 1 }),
    formatDateTime(m.taken_at ?? m.created_at, m.taken_tz ?? 'Asia/Tokyo'),
    cover ? t('albums.cover') : null,
  ]
    .filter(Boolean)
    .join(' ')
  return (
    <li ref={drop.setNodeRef} data-testid="album-photo" data-media-id={m.id}>
      <button
        ref={drag.setNodeRef}
        type="button"
        aria-label={label}
        aria-pressed={editing ? on : undefined}
        onClick={() => (editing ? onToggle(m.id) : onOpen(index))}
        {...(editing ? drag.listeners : {})}
        className={`${CELL} ${editing ? 'cursor-grab touch-manipulation select-none' : ''} ${
          drag.isDragging ? 'opacity-40' : ''
        } ${drop.isOver && !drag.isDragging ? 'outline-2 -outline-offset-2 outline-brand-text' : ''}`}
      >
        <MediaThumb media={m}>
          {cover ? <Badge className="absolute left-1 top-1">{t('albums.cover')}</Badge> : null}
          {editing ? <CheckMark on={on} /> : null}
        </MediaThumb>
      </button>
    </li>
  )
}
