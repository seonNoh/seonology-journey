import { useTranslation } from 'react-i18next'
import { useMe } from '@/api/hooks'
import type { PartnerPresence } from '@/api/types'

function Dot({ name, online }: { name: string; online: boolean }) {
  const { t } = useTranslation()
  return (
    <span
      className="inline-flex items-center gap-1.5 text-caption font-medium text-gray-80 lg:text-sub"
      data-testid={`presence-${name}`}
    >
      <span
        aria-hidden
        className={`h-2.5 w-2.5 rounded-full ${online ? 'bg-ok' : 'border border-caption bg-white'}`}
      />
      <span>{name}</span>
      <span className="sr-only">{online ? t('presence.online') : t('presence.offline')}</span>
    </span>
  )
}

/** 설계서 8.3: 우측 `seon`·`kkogu` 접속 점. 방에 연결돼 있으면 방의 상대 상태를 우선한다 */
export function PresenceDots({ partner }: { partner?: PartnerPresence | null }) {
  const me = useMe()
  if (!me.data) return null
  const p = partner ?? me.data.partner
  return (
    <div className="flex items-center gap-3" aria-label="presence">
      <Dot name={me.data.username} online />
      <Dot name={p.username} online={p.online} />
    </div>
  )
}
