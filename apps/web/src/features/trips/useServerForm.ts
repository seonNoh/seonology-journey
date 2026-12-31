import { useEffect, useRef, useState, type Dispatch, type SetStateAction } from 'react'
import { isEdited, mergeForm } from './mergeForm'

/**
 * 서버 값으로 채우는 양식. 열 때 처음 값으로 되돌리고, 열려 있는 동안 서버 값이 바뀌면
 * 고치지 않은 칸만 따라간다. `source`는 서버 값으로 만든 양식이다.
 */
export function useServerForm<F extends object>(
  open: boolean,
  source: F,
): { form: F; setForm: Dispatch<SetStateAction<F>>; dirty: boolean } {
  const [form, setForm] = useState(source)
  const [base, setBase] = useState(source)
  const wasOpen = useRef(open)
  const key = JSON.stringify(source)

  useEffect(() => {
    const opened = open && !wasOpen.current
    wasOpen.current = open
    if (!open) return
    setForm((cur) => (opened ? source : mergeForm(base, cur, source).form))
    setBase(source)
  }, [open, key]) // eslint-disable-line react-hooks/exhaustive-deps

  return { form, setForm, dirty: open && isEdited(base, form) }
}
