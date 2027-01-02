import type { PublicShareDay, PublicShareItem } from './api'

export interface ShareSection {
  /** 촬영 날짜가 없는 사진의 묶음은 null이다 */
  date: string | null
  title: string | null
  cards: string[]
  /** `index`는 전체 사진에서의 순서이다 */
  items: { item: PublicShareItem; index: number }[]
}

/**
 * 이어진 같은 날짜의 사진을 한 묶음으로 만든다. 여행은 촬영 순서, 앨범은 고른 순서를 그대로 지킨다.
 * 사진이 없는 날도 카드가 있으면 그 날짜의 자리에 넣는다. 아직 받지 않은 쪽의 날짜는 사진을 받은 뒤에 넣는다.
 */
export function shareSections(
  items: PublicShareItem[],
  days: PublicShareDay[],
  hasMore: boolean,
): ShareSection[] {
  const sections: ShareSection[] = []
  const waiting = days
    .filter((d) => d.cards.length > 0)
    .sort((a, b) => (a.date < b.date ? -1 : a.date > b.date ? 1 : 0))
  const planned = (d: PublicShareDay): ShareSection => ({
    date: d.date,
    title: d.title ?? null,
    cards: d.cards,
    items: [],
  })
  items.forEach((item, index) => {
    const date = item.taken_on ?? null
    if (sections.length === 0 || sections[sections.length - 1].date !== date) {
      while (date && waiting.length > 0 && waiting[0].date < date)
        sections.push(planned(waiting.shift()!))
      sections.push(
        date && waiting[0]?.date === date
          ? planned(waiting.shift()!)
          : { date, title: null, cards: [], items: [] },
      )
    }
    sections[sections.length - 1].items.push({ item, index })
  })
  return hasMore ? sections : [...sections, ...waiting.map(planned)]
}
