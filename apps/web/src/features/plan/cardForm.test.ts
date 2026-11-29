import { describe, expect, it } from 'vitest'
import { buildCreate, buildDetails, emptyForm, parseAlarms, validateForm } from './cardForm'

const base = emptyForm('dining', { dayId: 'day-1' })

describe('cardForm', () => {
  it('알람 입력을 분 배열로 바꾼다', () => {
    expect(parseAlarms('60, 10')).toEqual([60, 10])
    expect(parseAlarms('')).toEqual([])
    expect(parseAlarms('60, abc')).toBeNull()
    expect(parseAlarms('-5')).toBeNull()
  })

  it('필수 값을 검사한다', () => {
    expect(validateForm(base)).toBe('title')
    expect(validateForm({ ...base, title: '이치란' })).toBeNull()
    expect(validateForm({ ...emptyForm('transit', { dayId: '' }), title: '교통' })).toBe('day')
    expect(
      validateForm({ ...emptyForm('schedule', { dayId: '' }), title: '일정', status: 'confirmed' }),
    ).toBe('day')
    expect(validateForm({ ...emptyForm('schedule', { dayId: '' }), title: '일정' })).toBeNull()
    expect(
      validateForm({ ...base, title: 'x', start: '2026-12-03T10:00', end: '2026-12-03T09:00' }),
    ).toBe('range')
    expect(validateForm({ ...base, title: 'x', alarmMinutes: 'a' })).toBe('alarm')
  })

  it('방문예정 카드는 후보 상태이고 일차가 없다', () => {
    const f = emptyForm('visit_candidate', { dayId: 'day-1' })
    expect(f.status).toBe('candidate')
    expect(f.dayId).toBe('')
  })

  it('카테고리 기본 알람(설계서 6.7)', () => {
    expect(emptyForm('transit', { dayId: 'd' }).alarmMinutes).toBe('60')
    expect(emptyForm('lodging', { dayId: 'd' }).alarmMinutes).toBe('60')
    expect(emptyForm('schedule', { dayId: 'd' }).alarmMinutes).toBe('30')
    expect(emptyForm('dining', { dayId: 'd' }).alarmMinutes).toBe('30')
    expect(emptyForm('etc', { dayId: 'd' }).alarmMinutes).toBe('')
  })

  it('상세 값은 정의된 필드만 싣고 숫자는 숫자로 보낸다', () => {
    const d = buildDetails({
      ...emptyForm('lodging', { dayId: 'd' }),
      details: { nights: '2', hotel_type: 'ryokan', room_type: ' ', bogus: 'x' },
    }) as unknown as Record<string, unknown>
    expect(d).toEqual({ category: 'lodging', nights: 2, hotel_type: 'ryokan' })
  })

  it('만들기 요청: 시간은 여정 시간대 기준 UTC로, 비용 통화는 금액이 있을 때만', () => {
    const body = buildCreate(
      { ...base, title: ' 이치란 ', start: '2026-12-03T12:30', costAmount: '1490' },
      'Asia/Tokyo',
      3,
    ) as unknown as Record<string, unknown>
    expect(body.title).toBe('이치란')
    expect(body.start_at).toBe('2026-12-03T03:30:00.000Z')
    expect(body.cost_amount).toBe(1490)
    expect(body.cost_currency).toBe('JPY')
    expect(body.sort_order).toBe(3)
    const none = buildCreate({ ...base, title: 'x' }, 'Asia/Tokyo') as unknown as Record<
      string,
      unknown
    >
    expect(none.cost_currency).toBeNull()
    expect('sort_order' in none).toBe(false)
  })
})
