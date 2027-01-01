import { QueryClientProvider, type QueryClient } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import i18n from '@/app/i18n'
import { createQueryClient } from '@/app/queryClient'
import { ToastProvider } from '@/components/Toast'
import { buildTimeline, timelineLeaks } from '../../../../e2e/fixtures/timeline'
import { SEED_ZONE } from '../../../../e2e/mock-server/places-seed'
import { parseTimeline } from './parse'
import { readTimeline } from './readTimeline'
import { TimelineImport } from './TimelineImport'

// jsdom에는 Worker가 없어 같은 함수를 바로 부른다. Worker는 E2E에서 확인한다
vi.mock('./readTimeline', () => ({ readTimeline: vi.fn() }))

let qc: QueryClient
let zonesFail: boolean
/** 이 순서의 묶음을 한 번 실패시킨다 */
let failAt: number | null
let sent: { key: string; body: { visits: unknown[] } }[]
/** 지금 고른 파일의 내용 */
let text: string
const reply = (data: unknown, status = 200) => ({ data, response: new Response(null, { status }) })
const broken = () => ({
  error: { error: { code: 'VALIDATION_FAILED', message: 'x' } },
  response: new Response(null, { status: 400 }),
})

beforeEach(async () => {
  await i18n.changeLanguage('ko')
  localStorage.clear()
  sessionStorage.clear()
  qc = createQueryClient()
  zonesFail = false
  failAt = null
  sent = []
  vi.mocked(readTimeline).mockReset()
  vi.mocked(readTimeline).mockImplementation(({ sub, zones }) =>
    parseTimeline(text, { sub, zones }),
  )
  vi.spyOn(api, 'GET').mockImplementation((async (path: string) => {
    if (path === '/api/v1/me') return reply({ sub: 'mock-sub-seon' })
    if (path === '/api/v1/private-zones')
      return zonesFail
        ? broken()
        : reply({
            items: [{ id: 'z', label: 'z', geom: SEED_ZONE, radius_m: 300, version: 1 }],
            nextCursor: null,
          })
    throw new Error(path)
  }) as never)
  vi.spyOn(api, 'POST').mockImplementation((async (
    _path: string,
    o: { headers: Record<string, string>; body: { visits: unknown[] } },
  ) => {
    sent.push({ key: o.headers['Idempotency-Key'], body: o.body })
    if (sent.length === failAt) return broken()
    return reply({ created: o.body.visits.length, duplicates: 0, skipped_private: 0 })
  }) as never)
})
afterEach(() => {
  qc.clear()
  vi.restoreAllMocks()
})

const show = () =>
  render(
    <QueryClientProvider client={qc}>
      <ToastProvider>
        <MemoryRouter>
          <TimelineImport />
        </MemoryRouter>
      </ToastProvider>
    </QueryClientProvider>,
  )
const choose = async (content: string) => {
  text = content
  await waitFor(() => expect(screen.getByTestId('timeline-pick')).toBeEnabled())
  const file = new File([content], 'Timeline.json', { type: 'application/json' })
  fireEvent.change(screen.getByTestId('timeline-file'), { target: { files: [file] } })
}
const toggle = (year: number) =>
  fireEvent.click(within(screen.getByTestId(`timeline-year-${year}`)).getByRole('switch'))

describe('지난 기록 가져오기', () => {
  it('고른 연도만 보내고, 좌표를 화면과 저장소와 콘솔에 남기지 않는다', async () => {
    const logs = (['log', 'info', 'warn', 'error', 'debug'] as const).map((m) =>
      vi.spyOn(console, m).mockImplementation(() => {}),
    )
    const f = buildTimeline()
    show()
    await choose(f.text)
    await screen.findByTestId('timeline-years')
    const n = f.expected.filter((v) => v.year === 2026).length
    expect(screen.getByTestId('timeline-year-2026')).toHaveTextContent(`${n}건`)
    expect(screen.getByTestId('timeline-send')).toBeDisabled()
    expect(sent).toEqual([])
    toggle(2026)
    fireEvent.click(screen.getByTestId('timeline-send'))
    const result = await screen.findByTestId('timeline-result')
    expect(sent).toHaveLength(1)
    expect(sent[0].body.visits).toHaveLength(n)
    const skipped = Object.values(f.skipped).reduce((a, b) => a + b, 0)
    expect(result).toHaveTextContent(`추가${n}건중복1건제외${skipped}건`)

    expect(timelineLeaks(JSON.stringify(sent))).toEqual([])
    expect(timelineLeaks(document.body.innerHTML)).toEqual([])
    expect([localStorage.length, sessionStorage.length]).toEqual([0, 0])
    for (const log of logs) expect(log).not.toHaveBeenCalled()
  })

  it('보내지 못하면 같은 키로 이어서 보낸다', async () => {
    show()
    await choose(buildTimeline({ normal: 497 }).text)
    fireEvent.click(await screen.findByTestId('timeline-all'))
    failAt = 2
    fireEvent.click(screen.getByTestId('timeline-send'))
    fireEvent.click(await screen.findByRole('button', { name: '이어서 보내기' }))
    expect(await screen.findByTestId('timeline-result')).toHaveTextContent('추가501건')
    expect(sent.map((s) => s.body.visits.length)).toEqual([500, 1, 1])
    expect(sent[2]).toEqual(sent[1])
    expect(sent[0].key).not.toBe(sent[1].key)
  })

  it('구역을 확인하지 못하면 파일을 읽지 않는다', async () => {
    show()
    await waitFor(() => expect(screen.getByTestId('timeline-pick')).toBeEnabled())
    zonesFail = true
    await choose(buildTimeline().text)
    expect(await screen.findByRole('alert')).toHaveTextContent('기록 제외 구역을 확인하지 못해')
    expect(readTimeline).not.toHaveBeenCalled()
  })

  it('지원하지 않거나 깨진 파일은 내용 없이 이유만 알린다', async () => {
    show()
    await choose('[]')
    expect(await screen.findByRole('alert')).toHaveTextContent('지원하지 않는 형식')
    await choose('{"semanticSegments":[34.1234')
    await waitFor(() =>
      expect(screen.getByRole('alert')).toHaveTextContent('파일을 읽을 수 없습니다'),
    )
    expect(timelineLeaks(document.body.innerHTML)).toEqual([])
  })

  it('일본어 화면에는 한글이 없다', async () => {
    await i18n.changeLanguage('ja')
    show()
    await choose(buildTimeline().text)
    fireEvent.click(await screen.findByTestId('timeline-all'))
    fireEvent.click(screen.getByTestId('timeline-send'))
    await screen.findByTestId('timeline-result')
    expect(document.body.innerHTML).not.toMatch(/[\u3131-\u318e\uac00-\ud7a3]/)
  })
})
