import { bad, HttpError, route } from '../http'
import { listChanges } from '../changes'

route('GET', '/api/v1/sync/changes', 'listSyncChanges', (c) => {
  const limit = Number(c.query.get('limit') ?? 500)
  if (!Number.isInteger(limit) || limit < 1 || limit > 500) throw bad('limit는 1~500입니다.')
  const from = c.query.get('from')
  if (from !== null && from !== 'start' && from !== 'now') throw bad('from은 start 또는 now입니다.')
  const page = listChanges(c.user, c.query.get('cursor'), from, limit)
  if (page === 'invalid') throw bad('cursor가 올바르지 않습니다.')
  if (page === 'expired')
    throw new HttpError(
      410,
      'CURSOR_EXPIRED',
      '보관 기간이 지난 커서입니다. 처음부터 다시 받으세요.',
    )
  return { status: 200, body: page }
})
