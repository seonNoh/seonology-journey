/**
 * 양식의 3방향 병합. 내가 고치지 않은 칸은 최신 값을 따르고, 고친 칸은 내 입력을 남긴다.
 * 같은 칸을 양쪽이 다르게 고쳤으면 그 칸의 경로를 돌려준다. `nested`에 적은 칸은 안쪽 항목마다 비교한다.
 */
type Dict = Record<string, unknown>

const same = (a: unknown, b: unknown) => JSON.stringify(a ?? '') === JSON.stringify(b ?? '')

function merge(
  base: Dict,
  mine: Dict,
  theirs: Dict,
  nested: readonly string[],
  prefix: string,
  conflicts: string[],
): Dict {
  const out: Dict = {}
  for (const k of new Set([...Object.keys(mine), ...Object.keys(theirs)])) {
    if (nested.includes(k)) {
      out[k] = merge(base[k] as Dict, mine[k] as Dict, theirs[k] as Dict, [], `${k}.`, conflicts)
      continue
    }
    const touched = !same(mine[k], base[k])
    if (touched && !same(theirs[k], base[k]) && !same(mine[k], theirs[k]))
      conflicts.push(prefix + k)
    const v = touched ? mine[k] : theirs[k]
    if (v !== undefined) out[k] = v
  }
  return out
}

export function mergeForm<F extends object>(
  base: F,
  mine: F,
  theirs: F,
  nested: readonly string[] = [],
): { form: F; conflicts: string[] } {
  const conflicts: string[] = []
  const form = merge(base as Dict, mine as Dict, theirs as Dict, nested, '', conflicts) as F
  return { form, conflicts }
}

/** 처음 값에서 바뀐 칸이 있는지 */
export function isEdited<F extends object>(
  base: F,
  form: F,
  nested: readonly string[] = [],
): boolean {
  const b = base as Dict
  const f = form as Dict
  return [...new Set([...Object.keys(b), ...Object.keys(f)])].some((k) =>
    nested.includes(k) ? isEdited(b[k] as Dict, f[k] as Dict) : !same(b[k], f[k]),
  )
}
