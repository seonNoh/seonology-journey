import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import * as uploads from '@/api/uploads'
import { LostUploadError, putParts, putWhole } from './transfer'
import { FakeXhr, partsOf, targetOf, uploadOf } from './testServer'

const live = () => new AbortController().signal
const bytes = (n: number) => new Blob(['x'.repeat(n)])
/** 서명할 때마다 주소의 세대가 올라간다 */
let signed: number[][]

beforeEach(() => {
  // 기다리는 시간을 실제로 기다리지 않고 바로 다음 시각으로 넘긴다
  vi.useFakeTimers().setTimerTickMode('nextTimerAsync')
  FakeXhr.install()
  signed = []
  vi.spyOn(uploads, 'signParts').mockImplementation(async (_id, numbers) => {
    signed.push(numbers)
    return numbers.map((number) => ({
      number,
      target: targetOf(`http://r2.test/part/${number}?g=${signed.length}`),
    }))
  })
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('조각 전송', () => {
  it('저장소에 없는 조각만 20개씩 서명받아 세 개씩 보낸다', async () => {
    let most = 0
    FakeXhr.reply = (xhr) => {
      setTimeout(() => xhr.finish(), 100)
      most = Math.max(most, FakeXhr.sent.filter((x) => x.status === 0).length)
      return 'hold'
    }
    const sent: number[] = []
    const etags = await putParts(partsOf(25, [1, 3]), bytes(245), (n) => sent.push(n), live())
    expect(FakeXhr.sent.map((x) => x.part).sort((a, b) => a - b)).toEqual(
      Array.from({ length: 25 }, (_, i) => i + 1).filter((n) => n !== 1 && n !== 3),
    )
    expect(FakeXhr.sent.find((x) => x.part === 25)!.body.size).toBe(5)
    expect(most).toBe(3)
    expect(signed.map((n) => n.length)).toEqual([20, 3])
    expect([sent[0], sent.at(-1)]).toEqual([20, 245])
    expect([etags.get(1), etags.get(2), etags.size]).toEqual(['"s1"', '"e"', 25])
  })

  it('403이면 남은 조각만 다시 서명받아 보낸다', async () => {
    FakeXhr.reply = (xhr) => (xhr.part > 2 && xhr.url.endsWith('g=1') ? 403 : 200)
    await putParts(partsOf(8), bytes(80), () => {}, live())
    const ok = FakeXhr.sent.filter((x) => x.status === 200).map((x) => x.part)
    expect(ok.sort()).toEqual([1, 2, 3, 4, 5, 6, 7, 8])
    expect(signed).toHaveLength(2)
    expect(FakeXhr.sent.filter((x) => x.part <= 2)).toHaveLength(2)
  })

  it('새 주소도 계속 403이면 포기한다', async () => {
    FakeXhr.reply = () => 403
    await expect(putParts(partsOf(1), bytes(10), () => {}, live())).rejects.toMatchObject({
      reason: 'storage',
    })
    expect(FakeXhr.sent).toHaveLength(4)
  })

  it('연결 오류와 503은 간격을 늘리며 다시 보낸다', async () => {
    const replies = [0, 503, 200]
    FakeXhr.reply = () => replies.shift()!
    await putParts(partsOf(1), bytes(10), () => {}, live())
    expect(FakeXhr.sent).toHaveLength(3)

    FakeXhr.reply = () => 0
    await expect(putParts(partsOf(1), bytes(10), () => {}, live())).rejects.toMatchObject({
      reason: 'network',
    })
    expect(FakeXhr.sent).toHaveLength(3 + 6)
  })

  it('404이면 업로드가 사라진 것으로 알리고 나머지 조각을 멈춘다', async () => {
    FakeXhr.reply = (xhr) => (xhr.part === 2 ? 404 : 'hold')
    await expect(putParts(partsOf(9), bytes(90), () => {}, live())).rejects.toBeInstanceOf(
      LostUploadError,
    )
    expect(FakeXhr.sent.filter((x) => x.aborted).map((x) => x.part)).toEqual([1, 3])
  })

  it('멈추면 보내던 조각을 중단하고 새 조각을 시작하지 않는다', async () => {
    FakeXhr.reply = () => 'hold'
    const controller = new AbortController()
    const sending = putParts(partsOf(9), bytes(90), () => {}, controller.signal)
    await vi.waitFor(() => expect(FakeXhr.sent).toHaveLength(3))
    controller.abort()
    await expect(sending).rejects.toMatchObject({ name: 'AbortError' })
    expect(FakeXhr.sent.every((x) => x.aborted)).toBe(true)
    expect(FakeXhr.sent).toHaveLength(3)
  })

  it('한 번에 보내는 파일은 서명한 헤더로 보내고, 403이면 주소를 다시 받는다', async () => {
    const fresh = uploadOf({ target: targetOf('http://r2.test/fresh') })
    vi.spyOn(uploads, 'getUpload').mockResolvedValue(fresh)
    FakeXhr.reply = (xhr) => (xhr.url.endsWith('fresh') ? 200 : 403)
    await putWhole(uploadOf(), bytes(3), () => {}, live())
    expect(FakeXhr.sent.map((x) => x.url)).toEqual(['http://r2.test/whole', 'http://r2.test/fresh'])
    expect(FakeXhr.sent[0].headers).toEqual({ 'Content-Type': 'image/png' })
  })
})
