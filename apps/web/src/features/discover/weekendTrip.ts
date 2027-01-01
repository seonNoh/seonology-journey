import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, ApiError, unwrap, withIdempotencyKey } from '@/api/client'
import { qk } from '@/api/keys'
import type { AreaRecommendation, TripCreateRequest, TripDetail } from '@/api/types'
import { uuid7 } from '@/api/uuid7'
import { localName } from '@/features/places/placeMeta'
import { cardBody, tripBody } from './model'

type CardBody = ReturnType<typeof cardBody>

/** 만들고 있는 여행 하나. 다시 눌러도 키와 본문이 같아야 서버가 같은 요청으로 본다 */
interface Draft {
  tripKey: string
  trip: TripCreateRequest
  cards: { key: string; body: CardBody }[]
  detail?: TripDetail
  done: number
}

/** 끝나지 않은 여행. 화면을 옮겼다가 돌아와도 이어서 만들도록 화면 밖에 둔다 */
const drafts = new Map<string, Draft>()

export interface WeekendChoice {
  area: AreaRecommendation
  saturday: string
  nights: 0 | 1
}

const draftId = ({ area, saturday, nights }: WeekendChoice) =>
  `${saturday}:${nights}:${area.area_code}`

/** 중간에 멈춘 여행. 없으면 undefined이다 */
export const unfinished = (choice: WeekendChoice): Readonly<Draft> | undefined => {
  const draft = drafts.get(draftId(choice))
  return draft?.detail ? draft : undefined
}

async function createAll(draft: Draft): Promise<TripDetail> {
  draft.detail ??= await unwrap(
    api.POST('/api/v1/trips', { ...withIdempotencyKey(draft.tripKey), body: draft.trip }),
  )
  const { trip, days } = draft.detail
  const first = days.reduce((a, b) => (b.day_number < a.day_number ? b : a))
  // 코스의 순서대로 하나씩 보낸다. 실패하면 남은 카드부터 이어서 보낸다
  while (draft.done < draft.cards.length) {
    const { key, body } = draft.cards[draft.done]
    await unwrap(
      api.POST('/api/v1/trips/{tripId}/cards', {
        ...withIdempotencyKey(key),
        params: { path: { tripId: trip.id } },
        body: { ...body, day_id: first.id },
      }),
    )
    draft.done++
  }
  return draft.detail
}

/** 주말 지역을 여행으로 만든다. 첫날에 코스 순서대로 카드를 넣는다 */
export function useWeekendTrip() {
  const qc = useQueryClient()
  const { t, i18n } = useTranslation()
  return useMutation({
    mutationFn: async (choice: WeekendChoice) => {
      const id = draftId(choice)
      let draft = drafts.get(id)
      if (!draft) {
        const { area, saturday, nights } = choice
        const name = localName(area.area_name, i18n.language)
        draft = {
          tripKey: uuid7(),
          trip: tripBody(t, area, name, saturday, nights),
          cards: area.places.map((place, i) => ({
            key: uuid7(),
            body: cardBody(place, i + 1, i18n.language),
          })),
          done: 0,
        }
        drafts.set(id, draft)
      }
      try {
        const detail = await createAll(draft)
        drafts.delete(id)
        return detail
      } catch (e) {
        // 만들던 여행을 그사이 지웠으면 이어서 만들 수 없으므로 다음에는 새로 만든다
        if (e instanceof ApiError && e.status === 404) drafts.delete(id)
        throw e
      }
    },
    onSettled: () => qc.invalidateQueries({ queryKey: qk.trips }),
  })
}
