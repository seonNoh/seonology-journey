import { QueryClientProvider, type QueryClient } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import { applyCardChanged, qk } from '@/api/hooks'
import type { PlanCard, Trip } from '@/api/types'
import i18n from '@/app/i18n'
import { ko } from '@/app/locales/ko'
import { createQueryClient } from '@/app/queryClient'
import { ToastProvider } from '@/components/Toast'
import { CardSheet } from './CardSheet'

const trip = { id: 'trip-1', timezone: 'Asia/Tokyo', countries: ['JP'] } as unknown as Trip
const cardV = (version: number, title: string) =>
  ({
    id: 'card-1',
    trip_id: trip.id,
    day_id: null,
    category: 'schedule',
    status: 'planned',
    title,
    timezone: 'Asia/Tokyo',
    all_day: false,
    calendar_sync_on: false,
    alarm_minutes: [],
    details: { category: 'schedule' },
    version,
  }) as unknown as PlanCard

const conflictToasts = () =>
  screen.queryAllByTestId('toast').filter((el) => el.textContent === ko.error.conflict.card)

let qc: QueryClient
let serverCard: PlanCard

/** `cached`를 주면 시트에 넘긴 카드와 목록의 카드가 다른 상태로 연다 */
function openCard(card: PlanCard, cached = card) {
  serverCard = cached
  qc.setQueryData(qk.cards(trip.id), [cached])
  render(
    <QueryClientProvider client={qc}>
      <ToastProvider>
        <CardSheet open onClose={() => {}} trip={trip} days={[]} card={card} />
      </ToastProvider>
    </QueryClientProvider>,
  )
}

const partnerEdit = (card: PlanCard) =>
  act(async () =>
    applyCardChanged(qc, trip.id, {
      action: 'updated',
      card,
      version: card.version,
      actor: 'kkogu',
    }),
  )

beforeEach(async () => {
  await i18n.changeLanguage('ko')
  qc = createQueryClient()
  vi.spyOn(api, 'GET').mockImplementation((async (path: string) => ({
    data: { items: path.endsWith('/cards') ? [serverCard] : [], nextCursor: null },
    response: new Response(null, { status: 200 }),
  })) as never)
})

afterEach(() => {
  vi.restoreAllMocks()
  qc.clear()
})

describe('CardSheet 버전 충돌(설계서 7.3)', () => {
  it('저장이 409로 거절되면 최신 값으로 바꾸고 한 번만 알린다', async () => {
    const patch = vi.spyOn(api, 'PATCH').mockResolvedValue({
      error: { error: { code: 'VERSION_CONFLICT', message: 'conflict', currentVersion: 2 } },
      response: new Response(null, { status: 409 }),
    } as never)
    openCard(cardV(1, '이치란'))
    expect(conflictToasts()).toHaveLength(0)

    serverCard = cardV(2, '이치란 본점')
    await userEvent.click(screen.getByTestId('card-save'))
    await waitFor(() => expect(screen.getByTestId('f-title')).toHaveValue('이치란 본점'))
    expect(conflictToasts()).toHaveLength(1)

    // 다음 저장은 최신 버전으로 보낸다
    await userEvent.click(screen.getByTestId('card-save'))
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(2))
    expect(patch.mock.calls[1][1]).toMatchObject({ body: { version: 2 } })
  })

  it('409를 알린 뒤에도 다른 기기의 새 수정은 다시 알린다', async () => {
    vi.spyOn(api, 'PATCH').mockResolvedValue({
      error: { error: { code: 'VERSION_CONFLICT', message: 'conflict', currentVersion: 2 } },
      response: new Response(null, { status: 409 }),
    } as never)
    openCard(cardV(1, '이치란'))
    serverCard = cardV(2, '이치란 본점')
    await userEvent.click(screen.getByTestId('card-save'))
    await waitFor(() => expect(screen.getByTestId('f-title')).toHaveValue('이치란 본점'))

    await partnerEdit(cardV(3, '이치란 별관'))
    await waitFor(() => expect(screen.getByTestId('f-title')).toHaveValue('이치란 별관'))
    expect(conflictToasts()).toHaveLength(2)
  })

  it('저장하지 않은 상태에서 다른 기기가 수정하면 최신 값으로 바꾸고 한 번 알린다', async () => {
    openCard(cardV(1, '이치란'))
    await partnerEdit(cardV(2, '이치란 본점'))
    await waitFor(() => expect(screen.getByTestId('f-title')).toHaveValue('이치란 본점'))
    expect(conflictToasts()).toHaveLength(1)
  })

  it('목록보다 오래된 카드로 열어도 알리지 않고 최신 값과 버전으로 시작한다', async () => {
    const patch = vi.spyOn(api, 'PATCH').mockResolvedValue({
      data: cardV(4, '이치란 본점'),
      response: new Response(null, { status: 200 }),
    } as never)
    openCard(cardV(1, '이치란'), cardV(3, '이치란 본점'))
    expect(screen.getByTestId('f-title')).toHaveValue('이치란 본점')
    // 목록을 다시 읽은 뒤에도 알림이 없어야 한다
    await waitFor(() => expect(qc.isFetching()).toBe(0))
    expect(conflictToasts()).toHaveLength(0)

    await userEvent.click(screen.getByTestId('card-save'))
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(1))
    expect(patch.mock.calls[0][1]).toMatchObject({ body: { version: 3 } })
  })

  it.each([
    ['내 식별자를 아는 경우', { sub: 'me-sub' }],
    ['내 정보를 아직 받지 못한 경우', undefined],
  ])('내 저장의 WS 이벤트가 응답보다 먼저 와도 알리지 않는다: %s', async (_name, me) => {
    if (me) qc.setQueryData(qk.me, me)
    let respond!: (v: unknown) => void
    vi.spyOn(api, 'PATCH').mockReturnValue(new Promise((r) => (respond = r)) as never)
    openCard(cardV(1, '이치란'))
    fireEvent.change(screen.getByTestId('f-title'), { target: { value: '이치란 별관' } })
    await userEvent.click(screen.getByTestId('card-save'))

    const saved = { ...cardV(2, '이치란 별관'), updated_by: 'me-sub' }
    serverCard = saved
    await partnerEdit(saved)
    expect(conflictToasts()).toHaveLength(0)
    await act(async () => respond({ data: saved, response: new Response(null, { status: 200 }) }))
    await waitFor(() => expect(screen.getByTestId('card-save')).toBeEnabled())
    expect(conflictToasts()).toHaveLength(0)
    expect(screen.queryByTestId('card-conflict')).not.toBeInTheDocument()
    expect(screen.getByTestId('f-title')).toHaveValue('이치란 별관')
  })

  it('저장하지 않을 때도 내 다른 기기의 변경은 충돌로 알리지 않고 버전만 따라간다', async () => {
    qc.setQueryData(qk.me, { sub: 'me-sub' })
    openCard(cardV(1, '이치란'))
    await partnerEdit({ ...cardV(2, '이치란 본점'), updated_by: 'me-sub' })
    await waitFor(() => expect(screen.getByTestId('f-title')).toHaveValue('이치란 본점'))
    expect(conflictToasts()).toHaveLength(0)
  })

  it('입력 중에 상대가 다른 칸을 고치면 입력은 남기고 상대의 변경을 합쳐 저장한다', async () => {
    const patch = vi.spyOn(api, 'PATCH').mockResolvedValue({
      data: cardV(3, '이치란 (수정)'),
      response: new Response(null, { status: 200 }),
    } as never)
    openCard(cardV(1, '이치란'))
    fireEvent.change(screen.getByTestId('f-title'), { target: { value: '이치란 (수정)' } })
    await partnerEdit({ ...cardV(2, '이치란'), start_at: '2026-12-03T09:00:00Z' })

    expect(await screen.findByTestId('card-conflict')).toBeInTheDocument()
    expect(screen.queryAllByTestId('card-conflict-field')).toHaveLength(0)
    expect(screen.getByTestId('f-title')).toHaveValue('이치란 (수정)')
    expect(screen.getByTestId('f-start')).toHaveValue('2026-12-03T18:00')
    expect(conflictToasts()).toHaveLength(1)

    await userEvent.click(screen.getByTestId('card-save'))
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(1))
    expect(patch.mock.calls[0][1]).toMatchObject({
      body: { version: 2, title: '이치란 (수정)', start_at: '2026-12-03T09:00:00.000Z' },
    })
  })

  it('같은 칸을 고치면 두 값을 보이고, 고를 때만 최신 값으로 바꾼다', async () => {
    openCard(cardV(1, '이치란'))
    fireEvent.change(screen.getByTestId('f-title'), { target: { value: '내 제목' } })
    await partnerEdit(cardV(2, '상대 제목'))

    const row = await screen.findByTestId('card-conflict-field')
    expect(row).toHaveTextContent('내 제목')
    expect(row).toHaveTextContent('상대 제목')
    expect(screen.getByTestId('f-title')).toHaveValue('내 제목')

    await userEvent.click(screen.getByTestId('card-conflict-latest'))
    expect(screen.getByTestId('f-title')).toHaveValue('상대 제목')
    expect(screen.queryByTestId('card-conflict')).not.toBeInTheDocument()
  })
})
