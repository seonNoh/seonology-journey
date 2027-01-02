import { QueryClientProvider, type QueryClient } from '@tanstack/react-query'
import { act, render, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import type { MediaCluster } from '@/api/types'
import i18n from '@/app/i18n'
import { createQueryClient } from '@/app/queryClient'
import type { MapProps } from '@/components/mapTypes'
import { edgesOf, MediaMapView } from './MediaMapView'

let map: MapProps
vi.mock('@/components/LazyMap', () => ({
  LazyMap: (props: MapProps) => {
    map = props
    return null
  },
}))

const clusters: MediaCluster[] = [
  { geom: { lat: 35, lng: 139 }, count: 1, media_id: 'one', thumb_url: 'http://x/1' },
  { geom: { lat: 43, lng: 141 }, count: 7, media_id: 'many', thumb_url: 'http://x/2' },
]
let qc: QueryClient
let get: ReturnType<typeof vi.spyOn>
const queries = () =>
  get.mock.calls.map((c: unknown[]) => (c[1] as { params: { query: unknown } }).params.query)

beforeEach(async () => {
  await i18n.changeLanguage('ko')
  qc = createQueryClient()
  get = vi.spyOn(api, 'GET').mockResolvedValue({
    data: { items: clusters, nextCursor: null },
    response: new Response(null, { status: 200 }),
  } as never)
})
afterEach(() => {
  vi.restoreAllMocks()
  qc.clear()
})

it('지도를 맞출 때는 동서남북 끝의 묶음만 그리고, 지도의 범위를 읽은 뒤에는 모두 그린다', async () => {
  const at = (media_id: string, lat: number, lng: number): MediaCluster => ({
    media_id,
    geom: { lat, lng },
    count: 1,
  })
  const ends = [at('n', 36, 139.5), at('s', 35, 139.5), at('e', 35.5, 140), at('w', 35.5, 139)]
  const inside = Array.from({ length: 50 }, (_, i) => at(`in${i}`, 35.4 + i / 1000, 139.6))
  expect(edgesOf([...inside, ...ends]).map((c) => c.media_id)).toEqual(['e', 'w', 'n', 's'])
  get.mockResolvedValue({
    data: { items: [...inside, ...ends], nextCursor: null },
    response: new Response(null, { status: 200 }),
  } as never)
  render(
    <QueryClientProvider client={qc}>
      <MediaMapView onOpen={() => {}} />
    </QueryClientProvider>,
  )
  await waitFor(() => expect(map.markers).toHaveLength(4))
  // 서버는 요청마다 새 목록을 준다
  get.mockResolvedValue({
    data: { items: [...inside, ...ends], nextCursor: null },
    response: new Response(null, { status: 200 }),
  } as never)
  act(() => map.onViewChange!({ west: 139, south: 35, east: 140, north: 36, zoom: 9 }))
  expect(map.markers).toHaveLength(4)
  await waitFor(() => expect(map.markers).toHaveLength(54))
})

it('세계 전체를 먼저 읽고, 그다음부터 지도의 범위를 읽는다. 묶음은 확대하고 한 장은 연다', async () => {
  const onOpen = vi.fn()
  render(
    <QueryClientProvider client={qc}>
      <MediaMapView tripId="t1" onOpen={onOpen} />
    </QueryClientProvider>,
  )
  await waitFor(() => expect(map.markers).toHaveLength(2))
  expect(map.keepView).toBe(true)
  expect(queries()).toEqual([
    expect.objectContaining({
      bbox: '-180.00000,-85.00000,180.00000,85.00000',
      zoom: 13,
      trip: 't1',
    }),
  ])
  expect(map.markers.map((m) => m.count)).toEqual([undefined, 7])

  // 한 점만 있는 범위도 폭이 0이 되지 않는다
  act(() => map.onViewChange!({ west: 139, south: 35, east: 139, north: 35, zoom: 10 }))
  await waitFor(() => expect(queries()).toHaveLength(2))
  expect(queries()[1]).toMatchObject({ bbox: '138.99990,34.99990,139.00010,35.00010', zoom: 10 })

  await waitFor(() => expect(map.markers).toHaveLength(2))
  act(() => map.onMarkerClick!('many'))
  expect(map.target).toEqual({ lat: 43, lng: 141, zoom: 12 })
  expect(onOpen).not.toHaveBeenCalled()
  act(() => map.onMarkerClick!('one'))
  expect(onOpen).toHaveBeenCalledExactlyOnceWith('one')

  // 더 확대할 수 없으면 대표 사진을 연다
  act(() => map.onViewChange!({ west: 1, south: 1, east: 2, north: 2, zoom: 21 }))
  act(() => map.onMarkerClick!('many'))
  expect(onOpen).toHaveBeenLastCalledWith('many')
})
