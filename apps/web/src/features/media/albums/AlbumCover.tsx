import type { Album } from '@/api/types'
import { Icon } from '@/components/Icon'

/** 앨범 표지. 사진이 없으면 기호를 보인다 */
export function AlbumCover({ album, className = '' }: { album: Album; className?: string }) {
  return (
    <span
      className={`flex shrink-0 items-center justify-center overflow-hidden bg-bg-weak text-icon-soft ${className}`}
      aria-hidden
    >
      {album.cover_url ? (
        <img
          src={album.cover_url}
          alt=""
          loading="lazy"
          className="h-full w-full object-cover"
          data-testid="album-cover"
        />
      ) : (
        <Icon name="images" size={24} />
      )}
    </span>
  )
}
