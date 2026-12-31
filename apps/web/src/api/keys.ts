/** 조회 키를 한곳에 모은다. 앞부분이 같은 키는 함께 무효화되므로 순서를 바꾸지 않는다 */
export const qk = {
  me: ['me'] as const,
  settings: ['settings'] as const,
  trips: ['trips'] as const,
  trip: (id: string) => ['trip', id] as const,
  cards: (tripId: string) => ['cards', tripId] as const,
  cardCount: (tripId: string) => ['card-count', tripId] as const,
  /** 사진 조회 전체의 앞부분. 목록과 대표 사진이 이 아래에 있다 */
  media: ['media'] as const,
  mediaList: (filters: object, limit: number) => ['media', filters, limit] as const,
  tripCovers: ['media', 'covers'] as const,
  vouchers: (tripId: string, cardId: string) => ['vouchers', tripId, cardId] as const,
  expenses: (tripId: string) => ['expenses', tripId] as const,
  checklists: (tripId: string) => ['checklists', tripId] as const,
  calendars: ['calendars'] as const,
  failedJobs: (tripId: string) => ['failed-jobs', tripId] as const,
  highlights: (tripId: string) => ['highlights', tripId] as const,
  here: (tripId: string, lat?: string, lng?: string) =>
    lat === undefined ? (['here', tripId] as const) : (['here', tripId, lat, lng] as const),
}

/** 여행을 가리지 않고 한 종류의 모든 조회를 무효화할 때 쓰는 앞부분 */
export const qkAll = {
  trip: ['trip'] as const,
  cards: ['cards'] as const,
  cardCount: ['card-count'] as const,
  vouchers: ['vouchers'] as const,
  expenses: ['expenses'] as const,
  checklists: ['checklists'] as const,
  highlights: ['highlights'] as const,
}
