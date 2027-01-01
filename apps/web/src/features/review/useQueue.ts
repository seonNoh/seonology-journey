import { useCallback, useEffect, useRef, useState } from 'react'
import type { ReviewItem } from '@/api/types'
import { UNDO_MS } from '@/components/Toast'

/**
 * 확인함에서 한 일의 순서와 되돌리기.
 * 확정이나 제외를 되돌리는 요청이 API에 없으므로, 카드는 바로 치우고 요청은 되돌릴 수 있는 시간이 지난 뒤에 보낸다.
 * 화면을 떠나면 기다리던 요청을 바로 보낸다.
 */

const LATER_KEY = 'journey:review-later'

export const itemKey = (i: Pick<ReviewItem, 'kind' | 'id'>) => `${i.kind}:${i.id}`

function readLater(): string[] {
  try {
    const v: unknown = JSON.parse(sessionStorage.getItem(LATER_KEY) ?? '[]')
    return Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : []
  } catch {
    return []
  }
}

function writeLater(keys: readonly string[]) {
  try {
    sessionStorage.setItem(LATER_KEY, JSON.stringify(keys))
  } catch {
    /* 저장하지 못하면 이 화면에서만 미룬다 */
  }
}

interface Waiting {
  item: ReviewItem
  /** 함께 치운 카드. 영수증을 붙인 거래는 따로 확정하지 않는다 */
  joined?: ReviewItem
  /** 거래의 확정. 영수증을 붙이면 함께 확정되므로 따로 보내지 않는다 */
  confirms?: boolean
  /** 없으면 나중에 보기로 미룬 것이다 */
  commit?: () => Promise<unknown>
  timer?: number
}

export function useQueue(onError: (e: unknown, item: ReviewItem) => void) {
  const stack = useRef<Waiting[]>([])
  const [later, setLaterState] = useState<readonly string[]>(readLater)
  /** 치운 카드와 그때의 버전. 서버의 목록에서 빠질 때까지 다시 보이지 않게 한다 */
  const [gone, setGone] = useState<ReadonlyMap<string, number>>(new Map())
  const [undoable, setUndoable] = useState(0)
  const fail = useRef(onError)
  useEffect(() => {
    fail.current = onError
  })

  const setLater = useCallback((change: (cur: readonly string[]) => readonly string[]) => {
    setLaterState((cur) => {
      const next = change(cur)
      writeLater(next)
      return next
    })
  }, [])
  const sync = () => setUndoable(stack.current.length)
  const bringBack = useCallback(
    ({ item, joined }: Waiting) =>
      setGone((cur) => {
        const next = new Map(cur)
        next.delete(itemKey(item))
        if (joined) next.delete(itemKey(joined))
        return next
      }),
    [],
  )

  const commit = useCallback(
    (w: Waiting) => {
      window.clearTimeout(w.timer)
      stack.current = stack.current.filter((x) => x !== w)
      sync()
      w.commit?.().catch((e: unknown) => {
        bringBack(w)
        fail.current(e, w.item)
      })
    },
    [bringBack],
  )

  const act = useCallback(
    (
      item: ReviewItem,
      run: () => Promise<unknown>,
      { joined, confirms }: Pick<Waiting, 'joined' | 'confirms'> = {},
    ) => {
      const w: Waiting = { item, joined, confirms, commit: run }
      w.timer = window.setTimeout(() => commit(w), UNDO_MS)
      stack.current.push(w)
      setGone((cur) => {
        const next = new Map(cur).set(itemKey(item), item.version)
        if (joined) next.set(itemKey(joined), joined.version)
        return next
      })
      sync()
    },
    [commit],
  )

  /** 확정한 뒤에 붙일 거래를 알게 되었을 때 그 카드도 치운다. 이미 보냈거나 되돌렸으면 아무 일도 하지 않는다 */
  const join = useCallback((item: ReviewItem, joined: ReviewItem): boolean => {
    const w = stack.current.find((x) => x.commit && itemKey(x.item) === itemKey(item))
    const own = stack.current.find((x) => x.commit && itemKey(x.item) === itemKey(joined))
    // 거래를 제외했으면 그대로 보낸다
    if (!w || (own && !own.confirms)) return false
    if (own) {
      window.clearTimeout(own.timer)
      stack.current = stack.current.filter((x) => x !== own)
    }
    w.joined = joined
    setGone((cur) => new Map(cur).set(itemKey(joined), joined.version))
    sync()
    return true
  }, [])

  const postpone = useCallback(
    (item: ReviewItem) => {
      stack.current.push({ item })
      setLater((cur) => [...cur.filter((k) => k !== itemKey(item)), itemKey(item)])
      sync()
    },
    [setLater],
  )

  /** 한 일을 되돌리고 그 항목을 돌려준다. 정하지 않으면 마지막에 한 일이다 */
  const undo = useCallback(
    (item?: ReviewItem): ReviewItem | null => {
      const w = item
        ? stack.current.find((x) => itemKey(x.item) === itemKey(item))
        : stack.current[stack.current.length - 1]
      if (!w) return null
      stack.current = stack.current.filter((x) => x !== w)
      window.clearTimeout(w.timer)
      if (w.commit) bringBack(w)
      else setLater((cur) => cur.filter((k) => k !== itemKey(w.item)))
      sync()
      return w.item
    },
    [bringBack, setLater],
  )

  const showLater = useCallback(() => {
    stack.current = stack.current.filter((w) => w.commit)
    setLater(() => [])
    sync()
  }, [setLater])

  useEffect(() => {
    const flush = () => stack.current.filter((w) => w.commit).forEach(commit)
    window.addEventListener('pagehide', flush)
    return () => {
      window.removeEventListener('pagehide', flush)
      flush()
    }
  }, [commit])

  return {
    act,
    join,
    postpone,
    undo,
    showLater,
    canUndo: undoable > 0,
    isLater: (i: ReviewItem) => later.includes(itemKey(i)),
    isGone: (i: ReviewItem) => gone.get(itemKey(i)) === i.version,
  }
}
