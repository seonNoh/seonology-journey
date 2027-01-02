/** `id`를 `target`의 자리로 옮긴다. 뒤로 옮기면 그 사진의 뒤에, 앞으로 옮기면 앞에 놓인다 */
export function moveTo(ids: readonly string[], id: string, target: string): string[] {
  const from = ids.indexOf(id)
  const to = ids.indexOf(target)
  if (from < 0 || to < 0 || from === to) return [...ids]
  const next = ids.filter((x) => x !== id)
  next.splice(to, 0, id)
  return next
}

/** `order`의 순서로 늘어놓는다. `order`에 없는 항목은 원래 순서대로 뒤에 둔다 */
export function sortByOrder<T extends { id: string }>(
  items: readonly T[],
  order: readonly string[],
): T[] {
  const at = new Map(order.map((id, i) => [id, i]))
  const rank = (x: T) => at.get(x.id) ?? order.length
  return [...items].sort((a, b) => rank(a) - rank(b))
}
