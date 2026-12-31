import { useCallback, useEffect, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { getAccessToken } from '@/api/auth'
import { applyCardChanged, applyMediaUpdated } from '@/api/hooks'
import type { ContextAlertData, LocationPresence, PartnerPresence, WsEnvelope } from '@/api/types'
import { storedDeviceId } from '@/features/push/webPush'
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
/** 서버가 접속 토큰의 exp 시각에 닫을 때 쓰는 종료 코드(OpenAPI x-websocket.closeCodes) */
const CLOSE_TOKEN_EXPIRED = 4401
/** 4401 직후 바로 다시 연결하는 것은 이 간격마다 한 번까지만 허용한다(반복 종료로 인한 폭주 방지) */
const MIN_IMMEDIATE_GAP_MS = 3_000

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
    let lastImmediate = 0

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

    const connectLater = (refresh = false) => {
      const delay = Math.min(1000 * 2 ** attempt++, MAX_BACKOFF_MS)
      timer = window.setTimeout(() => void connect(refresh), delay)
    }

    const connect = async (refresh = false): Promise<void> => {
      let token: string | undefined
      try {
        token = await getAccessToken(refresh)
      } catch {
        // 네트워크 오류로 토큰을 갱신하지 못했다. 로그인은 유지되므로 나중에 다시 연결한다
        if (!disposed) connectLater(refresh)
        return
      }
      // 토큰이 없으면 로그아웃된 상태이다
      if (disposed || !token) return
      // 이 기기의 푸시 등록 ID를 알리면 서버가 접속 중인 기기에는 푸시를 보내지 않는다
      const deviceId = storedDeviceId()
      const query = deviceId ? `?deviceId=${encodeURIComponent(deviceId)}` : ''
      const ws = new WebSocket(`${env.wsBase}/ws/v1/trips/${tripId}${query}`, ['bearer', token])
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
      ws.onclose = (ev) => {
        setConnected(false)
        if (wsRef.current === ws) wsRef.current = null
        if (disposed) return
        // 토큰 만료로 닫힌 경우: 토큰을 갱신하고 기다리지 않고 바로 다시 연결한다
        if (ev.code === CLOSE_TOKEN_EXPIRED && Date.now() - lastImmediate > MIN_IMMEDIATE_GAP_MS) {
          lastImmediate = Date.now()
          attempt = 0
          void connect(true)
          return
        }
        connectLater()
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
