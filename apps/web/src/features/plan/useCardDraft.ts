import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useCards, useMe } from '@/api/hooks'
import type { CardCategory, PlanCard } from '@/api/types'
import { useToast } from '@/components/Toast'
import { loadAlarmDefaults } from '@/features/settings/alarmDefaults'
import { isEdited, mergeForm } from '@/features/trips/mergeForm'
import { emptyForm, formFromCard, type CardForm } from './cardForm'

/** 안쪽 항목마다 따로 비교하는 칸 */
const NESTED = ['details'] as const

interface Base {
  version: number
  form: CardForm
}

export interface FieldConflict {
  path: string
  mine: unknown
  theirs: unknown
}

interface Options {
  open: boolean
  onClose: () => void
  tripId: string
  card: PlanCard | null | undefined
  newCategory: CardCategory
  newDayId: string
  saving: boolean
}

const valueAt = (form: CardForm, path: string): unknown =>
  path.startsWith('details.')
    ? form.details[path.slice('details.'.length)]
    : form[path as keyof CardForm]

/**
 * 카드 양식의 상태와 버전 충돌(설계서 7.3). 비교 기준은 시트를 열 때의 최신 버전이다.
 * 다른 기기가 고치면 손대지 않은 칸은 최신 값을 따르고, 입력한 칸은 남긴 채 `conflict`로 알린다.
 */
export function useCardDraft(o: Options) {
  const { open, card, tripId, saving } = o
  const { t } = useTranslation()
  const { notify } = useToast()
  const cards = useCards(tripId).data
  const me = useMe(open && !!card).data
  const live = card ? cards?.find((c) => c.id === card.id) : undefined

  const start = (): Base => {
    // 목록을 다시 읽기 전에 받은 카드일 수 있으므로 더 새로운 쪽에서 시작한다
    const from = card && live && live.version > card.version ? live : card
    return from
      ? { version: from.version, form: formFromCard(from) }
      : {
          version: 0,
          form: emptyForm(o.newCategory, {
            dayId: o.newDayId,
            alarmDefaults: loadAlarmDefaults(),
          }),
        }
  }
  const [base, setBase] = useState(start)
  const [form, setForm] = useState(base.form)
  const [conflict, setConflict] = useState<FieldConflict[] | null>(null)
  /** 저장이 409로 거절되어 이미 충돌을 알린 버전 */
  const reported = useRef<number | null>(null)

  const openKey = `${open}:${card?.id ?? 'new'}:${o.newCategory}:${o.newDayId}`
  const lastKey = useRef(openKey)
  useEffect(() => {
    if (lastKey.current === openKey) return
    lastKey.current = openKey
    if (!open) return
    const next = start()
    setBase(next)
    setForm(next.form)
    setConflict(null)
    reported.current = null
  }, [openKey]) // eslint-disable-line react-hooks/exhaustive-deps

  const loaded = !!cards
  useEffect(() => {
    // 저장하는 동안 온 변경은 내 저장의 메아리일 수 있다. 저장이 끝난 뒤에 비교한다
    if (!open || !card || !loaded || saving) return
    if (!live) {
      notify(t('card.removedElsewhere'), 'error')
      o.onClose()
      return
    }
    if (live.version <= base.version) return
    const latest = formFromCard(live)
    const merged = mergeForm(base.form, form, latest, NESTED)
    const own = !!me?.sub && live.updated_by === me.sub
    if (!own && reported.current !== base.version) notify(t('error.conflict.card'), 'error')
    if (isEdited(base.form, form, NESTED) && (!own || merged.conflicts.length > 0))
      setConflict(
        merged.conflicts.map((path) => ({
          path,
          mine: valueAt(form, path),
          theirs: valueAt(latest, path),
        })),
      )
    setBase({ version: live.version, form: latest })
    setForm(merged.form)
  }, [live?.version, !live, loaded, saving]) // eslint-disable-line react-hooks/exhaustive-deps

  return {
    form,
    setForm,
    /** 저장할 때 보낼 버전 */
    version: base.version,
    dirty: open && isEdited(base.form, form, NESTED),
    conflict,
    keepMine: () => setConflict(null),
    useLatest: () => {
      setForm(base.form)
      setConflict(null)
    },
    /** 저장한 카드를 새 기준으로 삼는다 */
    accept: (saved: PlanCard) => {
      const next = formFromCard(saved)
      setBase({ version: saved.version, form: next })
      setForm(next)
      setConflict(null)
    },
    markReported: () => {
      reported.current = base.version
    },
  }
}
