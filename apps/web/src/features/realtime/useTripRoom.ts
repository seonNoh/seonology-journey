import { useCallback, useEffect, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { getAccessToken } from '@/api/auth'
import { applyCardChanged, applyMediaUpdated } from '@/api/hooks'
import type { ContextAlertData, LocationPresence, PartnerPresence, WsEnvelope } from '@/api/types'
import { env } from '@/lib/env'

export interface RoomState {
  connected: boolean
  partner: PartnerPresence | null
  alerts: { id: number; data: ContextAlertData }[]
  /** 이번 접속 중 상대가 바꾼 카드 알림용 최근 이벤트 */
  sendLocation: (loc: LocationPresence) => void
  dismissAlert: (id: number) => void
}

const MAX_BACKOFF_MS = 30_000

/** 설계서 7.2: `/ws/v1/trips/{tripId}` 연결과 이벤트 5종 처리 */
export function useTripRoom(tripId: string | undefined): RoomState {
  const qc = useQueryClient()
  const [connected, setConnected] = useState(false)
  const [partner, setPartner] = useState<PartnerPresence | null>(null)
  const [alerts, setAlerts] = useState<RoomState['alerts']>([])
  const wsRef = useRef<WebSocket | null>(null)
  const alertSeq = useRef(0)

  useEffect(() => {
    if (!tripId) return
    let disposed = false
    let attempt = 0
    let timer: number | undefined

    const handle = (env_: WsEnvelope) => {
      switch (env_.type) {
        case 'card.changed':
          applyCardChanged(qc, tripId, env_.data)
          break
        case 'media.updated':
          applyMediaUpdated(qc, env_.data)
          break
        case 'presence.partner':
          setPartner(env_.data)
          break
        case 'context.alert':
          setAlerts((cur) => [...cur.slice(-4), { id: ++alertSeq.current, data: env_.data }])
          break
        default:
          break
      }
    }

    const connect = async () => {
      const token = await getAccessToken()
      if (disposed || !token) return
      const ws = new WebSocket(`${env.wsBase}/ws/v1/trips/${tripId}`, ['bearer', token])
      wsRef.current = ws
      ws.onopen = () => {
        attempt = 0
        setConnected(true)
      }
      ws.onmessage = (ev) => {
        try {
          handle(JSON.parse(String(ev.data)) as WsEnvelope)
        } catch {
          /* 형식이 맞지 않는 메시지는 버린다 */
        }
      }
      ws.onclose = () => {
        setConnected(false)
        if (wsRef.current === ws) wsRef.current = null
        if (disposed) return
        const delay = Math.min(1000 * 2 ** attempt++, MAX_BACKOFF_MS)
        timer = window.setTimeout(connect, delay)
      }
      ws.onerror = () => ws.close()
    }
    void connect()

    return () => {
      disposed = true
      if (timer) window.clearTimeout(timer)
      const ws = wsRef.current
      wsRef.current = null
      ws?.close()
      setConnected(false)
      setPartner(null)
    }
  }, [tripId, qc])

  const sendLocation = useCallback((loc: LocationPresence) => {
    const ws = wsRef.current
    if (ws && ws.readyState === WebSocket.OPEN) {
      ws.send(
        JSON.stringify({ type: 'presence.location', data: loc, sentAt: new Date().toISOString() }),
      )
    }
  }, [])

  const dismissAlert = useCallback(
    (id: number) => setAlerts((cur) => cur.filter((a) => a.id !== id)),
    [],
  )

  return { connected, partner, alerts, sendLocation, dismissAlert }
}
