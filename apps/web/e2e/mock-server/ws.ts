import type { IncomingMessage } from 'node:http'
import type { Duplex } from 'node:stream'
import { WebSocketServer, type WebSocket } from 'ws'
import type { Spec } from './spec'
import { store, withOrigin } from './store'
import { decodeJwt, nowIso } from './util'

interface Peer {
  ws: WebSocket
  user: string
}

const rooms = new Map<string, Set<Peer>>()

export const wsStats = {
  connections: 0,
  subprotocols: [] as string[][],
  locationsReceived: 0,
  invalidOutgoing: [] as string[],
  invalidIncoming: [] as string[],
}

export function resetWs(): void {
  wsStats.connections = 0
  wsStats.subprotocols = []
  wsStats.locationsReceived = 0
  wsStats.invalidOutgoing = []
  wsStats.invalidIncoming = []
}

let specRef: Spec | null = null

const otherOf = (user: string) => (user === 'seon' ? 'kkogu' : 'seon')

export function emit(tripId: string, event: { type: string; data: unknown }, except?: Peer): void {
  const msg = { ...event, sentAt: nowIso() }
  const v = specRef?.schema('WsEnvelope')
  if (v && !v(msg)) {
    wsStats.invalidOutgoing.push(`${event.type}: ${specRef!.describeErrors(v)}`)
    return
  }
  for (const p of rooms.get(tripId) ?? [])
    if (p !== except && p.ws.readyState === p.ws.OPEN) p.ws.send(JSON.stringify(msg))
}

export function cardChanged(
  tripId: string,
  action: 'created' | 'updated' | 'reordered' | 'deleted',
  card: Record<string, any>,
  actor: string,
): void {
  emit(tripId, { type: 'card.changed', data: { action, card, version: card.version, actor } })
}

export function mediaUpdated(tripId: string, mediaId: string): void {
  const rec = store.media.get(mediaId)
  if (!rec) return
  const m = withOrigin(rec.item, store.origin)
  emit(tripId, {
    type: 'media.updated',
    data: {
      media_id: m.id,
      card_id: m.card_id ?? null,
      thumb_sm_url: m.thumb_sm_url ?? null,
      ai_status: m.ai_status,
      ai_tags: m.ai_tags,
      burst_group_id: m.burst_group_id ?? null,
    },
  })
}

/** 대기 중인 AI 분석이 끝난 것으로 처리하고 알린다 */
export function completeAi(tripId: string, mediaId: string): void {
  const rec = store.media.get(mediaId)
  if (!rec || rec.item.ai_status === 'done') return
  rec.item = {
    ...rec.item,
    ai_status: 'done',
    ai_scene: 'scenery',
    ai_tags: ['풍경', '업로드'],
    ai_caption: '업로드한 사진',
    ai_score: 0.5,
    version: rec.item.version + 1,
  }
  mediaUpdated(tripId, mediaId)
}

export function attachWebSocket(server: import('node:http').Server, spec: Spec): void {
  specRef = spec
  const wss = new WebSocketServer({
    noServer: true,
    handleProtocols: (protocols) => (protocols.has('bearer') ? 'bearer' : false),
  })

  server.on('upgrade', (req: IncomingMessage, socket: Duplex, head: Buffer) => {
    const url = new URL(req.url ?? '/', 'http://localhost')
    const m = /^\/ws\/v1\/trips\/([^/]+)$/.exec(url.pathname)
    const protos = String(req.headers['sec-websocket-protocol'] ?? '')
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean)
    const token = protos[0] === 'bearer' ? protos[1] : undefined
    const payload = token ? decodeJwt(token) : null
    const user = String(payload?.preferred_username ?? '')
    if (!m || !payload || (user !== 'seon' && user !== 'kkogu')) {
      socket.write('HTTP/1.1 401 Unauthorized\r\n\r\n')
      socket.destroy()
      return
    }
    const tripId = m[1]!
    if (!store.trips.has(tripId)) {
      socket.write('HTTP/1.1 404 Not Found\r\n\r\n')
      socket.destroy()
      return
    }
    wss.handleUpgrade(req, socket, head, (ws) => {
      wsStats.connections++
      wsStats.subprotocols.push(protos.map((p, i) => (i === 1 ? '<token>' : p)))
      const peer: Peer = { ws, user }
      const set = rooms.get(tripId) ?? new Set<Peer>()
      set.add(peer)
      rooms.set(tripId, set)
      // 상대는 접속 중이며 신주쿠 근처에 있다고 가정한다
      ws.send(
        JSON.stringify({
          type: 'presence.partner',
          data: {
            username: otherOf(user),
            online: true,
            location: {
              lat: 35.6905,
              lng: 139.7019,
              accuracy_m: 20,
              battery_pct: 64,
              recorded_at: nowIso(),
            },
            updated_at: nowIso(),
          },
          sentAt: nowIso(),
        }),
      )
      ws.on('message', (raw) => {
        try {
          const msg: any = JSON.parse(String(raw))
          const v = spec.schema('LocationPresenceEvent')
          const valid: boolean = v(msg)
          if (!valid) {
            wsStats.invalidIncoming.push(spec.describeErrors(v))
            return
          }
          wsStats.locationsReceived++
          emit(
            tripId,
            {
              type: 'presence.partner',
              data: { username: user, online: true, location: msg.data, updated_at: nowIso() },
            },
            peer,
          )
        } catch (e) {
          wsStats.invalidIncoming.push(String(e))
        }
      })
      ws.on('close', () => set.delete(peer))
    })
  })
}
