import { QueryClientProvider, type QueryClient } from '@tanstack/react-query'
import { act, render, screen, waitFor } from '@testing-library/react'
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

function openCard(card: PlanCard) {
  serverCard = card
  qc.setQueryData(qk.cards(trip.id), [card])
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
})
