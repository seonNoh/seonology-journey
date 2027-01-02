import {
  fetchShare,
  ShareBusyError,
  ShareEndedError,
  type PublicShare,
  type PublicShareItem,
} from './api'

interface LoadedPage {
  /** 이 쪽을 읽을 때 쓴 커서. 첫 쪽에는 없다 */
  cursor?: string
  items: PublicShareItem[]
  /** 사진 주소를 받은 때 */
  loadedAt: number
  /** 이미지 오류로 다시 읽은 때 */
  retriedAt?: number
}

export interface ShareState {
  /** 첫 쪽에만 오는 값 */
  head: Pick<PublicShare, 'title' | 'days'> | null
  items: PublicShareItem[]
  hasMore: boolean
  loading: boolean
  ended: boolean
  problem: { kind: 'failed' | 'busy'; retry: () => void } | null
}

/** 사진 주소의 유효 시간은 15분이다. 만료 직전의 주소를 쓰지 않도록 조금 일찍 바꾼다 */
const URL_LIFE = 14 * 60_000

/** 공유 화면의 자료. 쪽을 이어 받고, 사진 주소가 만료되면 그 쪽만 다시 읽는다 */
export class ShareStore {
  private state: ShareState = {
    head: null,
    items: [],
    hasMore: true,
    loading: false,
    ended: false,
    problem: null,
  }
  private pages: LoadedPage[] = []
  private next: string | undefined
  private refreshing = new Map<LoadedPage, Promise<boolean>>()
  private listeners = new Set<() => void>()

  constructor(private readonly token: string) {}

  subscribe = (listener: () => void) => {
    this.listeners.add(listener)
    return () => void this.listeners.delete(listener)
  }
  getState = () => this.state

  private set(change: Partial<ShareState>) {
    this.state = { ...this.state, ...change }
    this.listeners.forEach((l) => l())
  }

  private fail(e: unknown, retry: () => void) {
    if (e instanceof ShareEndedError)
      // 중지한 링크의 사진을 화면에 남기지 않는다
      this.set({ ended: true, head: null, items: [], hasMore: false, problem: null })
    else this.set({ problem: { kind: e instanceof ShareBusyError ? 'busy' : 'failed', retry } })
  }

  /** 다음 쪽을 읽는다. 공개할 수 없는 동영상만 있던 쪽은 비어서 오므로 사진이 나오거나 끝날 때까지 이어 읽는다 */
  more = async (): Promise<void> => {
    if (this.state.loading || !this.state.hasMore) return
    this.set({ loading: true, problem: null })
    try {
      let found = 0
      while (found === 0 && this.state.hasMore) {
        const cursor = this.next
        const page = await fetchShare(this.token, cursor)
        found = page.items.length
        this.pages.push({ cursor, items: page.items, loadedAt: Date.now() })
        this.next = page.nextCursor ?? undefined
        this.set({
          head: this.state.head ?? { title: page.title, days: page.days ?? [] },
          items: this.pages.flatMap((p) => p.items),
          hasMore: this.next !== undefined,
        })
      }
    } catch (e) {
      this.fail(e, () => void this.more())
    } finally {
      this.set({ loading: false })
    }
  }

  /**
   * 사진 주소가 만료되어 이미지 오류가 났을 때 그 사진이 있는 쪽을 다시 읽는다. 새 주소를 받았으면 true이다.
   * 파일이 없어서 난 오류로 계속 요청하지 않도록, 새 주소도 만료될 만큼 지나기 전에는 한 번만 읽는다.
   */
  refresh = (id: string): Promise<boolean> => {
    const page = this.pageOf(id)
    if (!page) return Promise.resolve(false)
    const running = this.refreshing.get(page)
    if (running) return running
    if (page.retriedAt !== undefined && Date.now() - page.retriedAt < URL_LIFE)
      return Promise.resolve(false)
    return this.reload(page)
  }

  /** 주소가 만료될 때가 지났으면 먼저 새로 받는다. 지금 쓸 수 있는 항목을 돌려준다 */
  current = async (id: string): Promise<PublicShareItem | undefined> => {
    const page = this.pageOf(id)
    if (page && this.isStale(id)) await (this.refreshing.get(page) ?? this.reload(page))
    return this.pageOf(id)?.items.find((m) => m.id === id)
  }

  isStale = (id: string): boolean => {
    const page = this.pageOf(id)
    return !!page && Date.now() - page.loadedAt >= URL_LIFE
  }

  private pageOf(id: string) {
    return this.pages.find((p) => p.items.some((m) => m.id === id))
  }

  private reload(page: LoadedPage): Promise<boolean> {
    const work = (async () => {
      page.retriedAt = Date.now()
      this.set({ problem: null })
      try {
        const fresh = new Map(
          (await fetchShare(this.token, page.cursor)).items.map((m) => [m.id, m]),
        )
        // 그사이 사진이 늘거나 줄어도 화면의 순서가 바뀌지 않게 주소만 바꾼다
        page.items = page.items.map((m) => fresh.get(m.id) ?? m)
        page.loadedAt = Date.now()
        this.set({ items: this.pages.flatMap((p) => p.items) })
        return true
      } catch (e) {
        this.fail(e, () => void this.reload(page))
        return false
      } finally {
        this.refreshing.delete(page)
      }
    })()
    this.refreshing.set(page, work)
    return work
  }
}
