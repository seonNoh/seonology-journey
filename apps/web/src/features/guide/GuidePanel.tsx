import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { navigateOutline } from 'ionicons/icons'
import { useCardVouchers, useHereContext, useTripMutations } from '@/api/hooks'
import type { PlanCard, Trip } from '@/api/types'
import { Badge, Button, Toggle } from '@/components/ui'
import { Icon } from '@/components/Icon'
import { useErrorReporter } from '@/hooks/useErrorReporter'
import { formatCountdown, formatDistance, formatTime } from '@/lib/format'
import type { RoomState } from '@/features/realtime/useTripRoom'
import { LocalAddressSheet } from './LocalAddressSheet'
import { readBatteryPct, useGeolocation, useNow, type Position } from './useGeolocation'

interface Props {
  trip: Trip
  cards: PlanCard[]
  room: RoomState
  /** 부모(지도)가 내 위치를 쓸 수 있게 알린다 */
  onPosition?: (p: Position | null) => void
}

/**
 * 현장 가이드(설계서 6.5, 8.3): 다음 출발 카운트다운·승강장, 주변 방문 예정 장소,
 * 현지어 주소 큰 글씨, 2인 위치 공유 토글.
 */
export function GuidePanel({ trip, cards, room, onPosition }: Props) {
  const { t } = useTranslation()
  const report = useErrorReporter()
  const { patch } = useTripMutations()
  const ongoing = trip.status === 'ongoing'
  const { pos, error } = useGeolocation(ongoing)
  const here = useHereContext(trip.id, ongoing ? pos : null)
  const now = useNow(1000)
  const [addressOpen, setAddressOpen] = useState(false)
  const [deviceShare, setDeviceShare] = useState(false)
  const lastSent = useRef(0)
  const briefingCard =
    here.data?.reservation_briefing?.card ?? cards.find((c) => c.category === 'lodging') ?? null
  const vouchers = useCardVouchers(trip.id, here.data?.reservation_briefing?.card.id)

  useEffect(() => onPosition?.(pos), [pos, onPosition])

  // 위치 공유: 정확도 100m 이하만 보낸다(설계서 7.2), 10초에 한 번
  useEffect(() => {
    if (!deviceShare || !pos || pos.accuracy > 100) return
    if (Date.now() - lastSent.current < 10_000) return
    lastSent.current = Date.now()
    void readBatteryPct().then((b) =>
      room.sendLocation({
        lat: pos.lat,
        lng: pos.lng,
        accuracy_m: pos.accuracy,
        // Battery Status API가 없는 브라우저는 값을 보내지 않는다(상대 화면에 배터리가 표시되지 않는다)
        ...(b === null ? {} : { battery_pct: b }),
        recorded_at: new Date().toISOString(),
      }),
    )
  }, [deviceShare, pos, room])

  const toggleShare = async (on: boolean) => {
    setDeviceShare(on)
    if (on && !trip.live_share_on) {
      try {
        await patch.mutateAsync({
          id: trip.id,
          body: { version: trip.version, live_share_on: true },
        })
      } catch (e) {
        setDeviceShare(false)
        report(e, 'trip')
      }
    }
  }

  const next = here.data?.next_departure
  const leaveMs = next ? new Date(next.leave_at).getTime() - now : 0
  const seg = next?.route?.segments[0]
  const platform =
    seg?.dep_platform ?? (next?.card.details as { dep_platform?: string } | undefined)?.dep_platform
  const partnerLoc = room.partner?.location

  return (
    <section
      aria-label={t('guide.title')}
      className="flex flex-col gap-3 rounded-card border border-line-soft bg-white p-4"
      data-testid="guide-panel"
    >
      <div className="flex items-center justify-between gap-2">
        <h2 className="flex items-center gap-2 text-head font-medium lg:text-h2">
          <Icon src={navigateOutline} className="text-[22px] text-primary" />
          {t('guide.title')}
        </h2>
        <div className="flex items-center gap-2">
          <span className="text-caption text-gray-80">{t('guide.share')}</span>
          <Toggle
            checked={deviceShare}
            onChange={toggleShare}
            label={t('guide.share')}
            id="guide-share"
          />
        </div>
      </div>

      {room.alerts.map((a) => (
        <div
          key={a.id}
          role="alert"
          className="flex items-start justify-between gap-2 rounded-md bg-warn-tint px-3 py-2 text-sub text-gray-100"
          data-testid="guide-alert"
        >
          <span>
            {'departure' in a.data
              ? t('guide.alertDeparture', {
                  title: a.data.departure.card.title,
                  time: formatTime(a.data.departure.leave_at, a.data.departure.card.timezone),
                })
              : t('guide.alertNearby', {
                  title: a.data.nearby_card.card.title,
                  distance: formatDistance(a.data.nearby_card.distance_m),
                })}
          </span>
          <button
            type="button"
            className="text-caption underline"
            onClick={() => room.dismissAlert(a.id)}
          >
            {t('common.close')}
          </button>
        </div>
      ))}

      {!ongoing ? (
        <p className="text-sub text-gray-80" data-testid="guide-inactive">
          {t('guide.onlyOngoing')}
        </p>
      ) : error ? (
        <p className="text-sub text-gray-80" data-testid="guide-geo-error">
          {t(`guide.geo.${error}`)}
        </p>
      ) : !pos ? (
        <p className="text-sub text-gray-80">{t('guide.locating')}</p>
      ) : (
        <>
          {next ? (
            <div className="rounded-md bg-primary-tint p-3" data-testid="guide-next">
              <p className="text-caption font-medium text-primary">{t('guide.nextDeparture')}</p>
              <p className="text-body font-medium">{next.card.title}</p>
              <div className="mt-1 flex flex-wrap items-baseline gap-x-4 gap-y-1">
                <span className="font-mono text-h2 text-primary" data-testid="guide-countdown">
                  {leaveMs > 0 ? formatCountdown(leaveMs) : t('guide.leaveNow')}
                </span>
                <span className="text-sub text-gray-80">
                  {t('guide.leaveAt')}{' '}
                  <span className="font-mono">{formatTime(next.leave_at, next.card.timezone)}</span>
                </span>
                {platform ? (
                  <span className="text-sub text-gray-80">
                    {t('guide.platform')}{' '}
                    <span className="font-mono font-medium text-gray-100">{platform}</span>
                  </span>
                ) : null}
              </div>
            </div>
          ) : (
            <p className="text-sub text-gray-80">{t('guide.noNext')}</p>
          )}

          <div>
            <p className="mb-1 text-sub font-medium text-gray-80">{t('guide.nearby')}</p>
            {here.data?.nearby_cards.length ? (
              <ul className="flex flex-col gap-1" data-testid="guide-nearby">
                {here.data.nearby_cards.map((n) => (
                  <li
                    key={n.card.id}
                    className="flex items-center justify-between gap-2 rounded-md border border-line px-3 py-2 text-sub"
                  >
                    <span className="truncate font-medium">{n.card.title}</span>
                    <span className="font-mono text-caption text-gray-80">
                      {formatDistance(n.distance_m)}
                    </span>
                  </li>
                ))}
              </ul>
            ) : (
              <p className="text-sub text-gray-80">{t('guide.noNearby')}</p>
            )}
          </div>
        </>
      )}

      {briefingCard ? (
        <div className="flex flex-col gap-2 border-t border-line pt-3" data-testid="guide-briefing">
          <p className="text-sub font-medium text-gray-80">{t('guide.briefing')}</p>
          <p className="text-body font-medium">
            {briefingCard.place_name_local ?? briefingCard.place_name ?? briefingCard.title}
          </p>
          {briefingCard.booking_ref ? (
            <p className="text-sub">
              {t('card.field.booking_ref')}{' '}
              <span className="font-mono font-medium">{briefingCard.booking_ref}</span>
            </p>
          ) : null}
          <div className="flex flex-wrap gap-2">
            <Button
              variant="primary"
              size="sm"
              onClick={() => setAddressOpen(true)}
              data-testid="guide-address"
            >
              {t('guide.showAddress')}
            </Button>
            {(vouchers.data ?? []).slice(0, 1).map((v) => (
              <a
                key={v.id}
                href={v.original_url ?? v.thumb_lg_url}
                target="_blank"
                rel="noreferrer"
                className="inline-flex min-h-8 items-center rounded-md bg-gray-05 px-3 text-sub font-medium hover:bg-gray-10"
              >
                {t('voucher.original')}
              </a>
            ))}
          </div>
        </div>
      ) : null}

      {room.partner ? (
        <p
          className="flex flex-wrap items-center gap-2 border-t border-line pt-3 text-sub"
          data-testid="guide-partner"
        >
          <Badge tone={room.partner.online ? 'ok' : 'neutral'}>{room.partner.username}</Badge>
          {partnerLoc ? (
            <span className="font-mono text-caption text-gray-80">
              {partnerLoc.lat.toFixed(4)}, {partnerLoc.lng.toFixed(4)} ·{' '}
              {formatTime(partnerLoc.recorded_at, trip.timezone)}
              {typeof partnerLoc.battery_pct === 'number' ? ` · ${partnerLoc.battery_pct}%` : ''}
            </span>
          ) : (
            <span className="text-caption text-gray-80">{t('guide.partnerNoLocation')}</span>
          )}
        </p>
      ) : null}

      <LocalAddressSheet
        card={briefingCard}
        open={addressOpen}
        onClose={() => setAddressOpen(false)}
      />
    </section>
  )
}
