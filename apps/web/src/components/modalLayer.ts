import { useEffect, useRef, type RefObject } from 'react'

/**
 * 시트와 확인 창이 함께 쓰는 층 관리. 열린 층마다 방문 기록을 하나씩 쌓아 뒤로 가기가 맨 위 층을 닫게 한다.
 * 기록에는 지금까지 쌓은 층 수만 적는다. 층이 닫히면서 다른 화면으로 이동하면 새 기록에는 이 값이 없으므로
 * 이동을 되돌리지 않는다.
 */
const DEPTH = 'journeyLayer'

interface Layer {
  requestClose: () => void
}

const layers: Layer[] = []
let ownPop = false
let syncTimer: number | undefined
let ownPopTimer: number | undefined
let prevOverflow = ''

const depth = () => Number((window.history.state as Record<string, unknown> | null)?.[DEPTH] ?? 0)

/** 층을 바꿔 여는 경우(하나를 닫고 바로 다른 것을 여는 경우)를 한 번에 처리하도록 다음 작업에서 맞춘다 */
function scheduleSync() {
  window.clearTimeout(syncTimer)
  syncTimer = window.setTimeout(() => {
    if (ownPop) return
    const cur = depth()
    if (cur < layers.length) {
      for (let i = cur + 1; i <= layers.length; i++)
        window.history.pushState({ ...window.history.state, [DEPTH]: i }, '')
    } else if (cur > layers.length) {
      ownPop = true
      window.history.go(layers.length - cur)
      // 돌아갈 기록이 없으면 popstate가 오지 않는다
      window.clearTimeout(ownPopTimer)
      ownPopTimer = window.setTimeout(() => (ownPop = false), 1000)
    }
  }, 0)
}

function onPopState() {
  if (ownPop) {
    ownPop = false
    scheduleSync()
  } else if (depth() < layers.length) {
    layers[layers.length - 1].requestClose()
    // 닫히지 않았으면(저장하지 않은 내용 확인) 기록을 다시 쌓는다
    scheduleSync()
  }
}

function addLayer(layer: Layer) {
  if (layers.length === 0) {
    prevOverflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    window.addEventListener('popstate', onPopState)
  }
  layers.push(layer)
  scheduleSync()
}

function removeLayer(layer: Layer) {
  layers.splice(layers.indexOf(layer), 1)
  if (layers.length === 0) document.body.style.overflow = prevOverflow
  scheduleSync()
}

/**
 * 시험 환경을 정리하기 전에 남은 예약, 이벤트, 방문 기록 표시를 지운다. 화면에서는 부르지 않는다.
 * jsdom을 정리해도 예약은 취소되지 않아 그 뒤에 실행되면 `window`가 없다.
 */
export function resetModalLayers() {
  window.clearTimeout(syncTimer)
  window.clearTimeout(ownPopTimer)
  window.removeEventListener('popstate', onPopState)
  if (layers.length > 0) document.body.style.overflow = prevOverflow
  layers.length = 0
  ownPop = false
  if (depth() > 0) window.history.replaceState(null, '')
}

const FOCUSABLE =
  'a[href],button:not(:disabled),input:not(:disabled),select:not(:disabled),textarea:not(:disabled),[tabindex]:not([tabindex="-1"])'

/** 초점 이동과 가두기, Escape와 뒤로 가기, 배경 스크롤 막기. `open`이 바뀔 때만 초점을 옮긴다 */
export function useModalLayer(
  open: boolean,
  ref: RefObject<HTMLElement | null>,
  onRequestClose: () => void,
  initialFocus: string,
) {
  const close = useRef(onRequestClose)
  useEffect(() => {
    close.current = onRequestClose
  })

  useEffect(() => {
    if (!open) return
    const trigger = document.activeElement
    const el = ref.current
    if (el && !el.contains(trigger))
      (
        el.querySelector<HTMLElement>(initialFocus) ?? el.querySelector<HTMLElement>(FOCUSABLE)
      )?.focus()

    const layer: Layer = { requestClose: () => close.current() }
    addLayer(layer)

    const onKey = (e: KeyboardEvent) => {
      if (layers[layers.length - 1] !== layer || e.isComposing) return
      if (e.key === 'Escape') close.current()
      if (e.key !== 'Tab' || !el) return
      const f = el.querySelectorAll<HTMLElement>(FOCUSABLE)
      if (f.length === 0) return
      const first = f[0]
      const last = f[f.length - 1]
      const outside = !el.contains(document.activeElement)
      if (e.shiftKey && (outside || document.activeElement === first)) {
        e.preventDefault()
        last.focus()
      } else if (!e.shiftKey && (outside || document.activeElement === last)) {
        e.preventDefault()
        first.focus()
      }
    }
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('keydown', onKey)
      removeLayer(layer)
      if (trigger instanceof HTMLElement && trigger.isConnected) trigger.focus()
    }
  }, [open, ref, initialFocus])
}
