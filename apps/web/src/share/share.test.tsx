import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { I18nextProvider } from 'react-i18next'
import type { Rolldown } from 'vite'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { SharePage } from '@/pages/SharePage'
import { shareWithoutAuth } from '../../vite.share.config'
import { shareToken, type PublicShareDay, type PublicShareItem } from './api'
import { i18n } from './i18n'
import { ja, ko } from './locale'
import { shareSections } from './sections'

/** 빌드 결과를 검사하는 단계만 실행하고 오류 문구를 돌려준다 */
function check(...files: object[]): string | undefined {
  const { generateBundle } = shareWithoutAuth()
  let failed: string | undefined
  const context = { error: (message: string) => (failed = message) }
  const bundle = Object.fromEntries(files.map((f, i) => [String(i), f]))
  ;(generateBundle as (this: unknown, o: unknown, b: Rolldown.OutputBundle) => void).call(
    context,
    {},
    bundle as unknown as Rolldown.OutputBundle,
  )
  return failed
}
const chunk = (code: string, ...modules: string[]) => ({
  type: 'chunk',
  fileName: 'assets/share/a.js',
  code,
  modules: Object.fromEntries(modules.map((m) => [m, {}])),
})
const html = (source: string) => ({ type: 'asset', fileName: 'share.html', source })

describe('공유 화면의 인증 코드 검사', () => {
  it('인증 코드가 없으면 통과한다', () => {
    expect(
      check(chunk('fetch(url)', '/w/src/share/main.tsx', '/w/src/api/schema.ts'), html('<html>')),
    ).toBeUndefined()
  })

  it.each([
    '/w/node_modules/.pnpm/keycloak-js@26.2.5/node_modules/keycloak-js/lib/keycloak.js',
    '/w/src/api/auth.ts',
    '/w/src/api/client.ts',
    '/w/src/api/hooks.ts',
    '/w/src/api/syncClient.ts',
    '/w/src/app/AuthContext.tsx',
    '/w/src/app/RequireAuth.tsx',
    '/w/src/lib/env.ts',
  ])('%s가 섞이면 실패한다', (id) => {
    expect(check(chunk('', id))).toContain(id.replace(/.*\/(src|node_modules)\//, '$1/'))
  })

  it.each([
    'https://auth/realms?client=KeyCloak',
    'oidc',
    'openid profile',
    'access_token',
    'refresh_token',
    'code_verifier',
    'headers.set("Authorization",t)',
    '`Bearer ${t}`',
    'useAuth()',
  ])('%s 글자가 있으면 실패한다', (code) => {
    expect(check(chunk(code))).toContain('글자')
    expect(check(html(code))).toContain('share.html')
  })
})

const share = { title: '겨울 여행', kind: 'trip', days: [] }
const photo = (id: string, v = 1): PublicShareItem => ({
  id,
  kind: 'photo',
  thumb_url: `http://r2.test/${id}?v=${v}`,
  view_url: `http://r2.test/${id}/view?v=${v}`,
  taken_on: '2026-12-03',
})
const reply = (status: number, body: unknown) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
/** 요청마다 차례로 응답한다. 더 부르면 시험이 실패한다 */
function serve(replies: (() => Response)[]) {
  const fetch = vi.fn(async (_request: Request) => {
    const next = replies.shift()
    if (!next) throw new Error('예상하지 않은 요청')
    return next()
  })
  vi.stubGlobal('fetch', fetch)
  return fetch
}
const cursors = (fetch: ReturnType<typeof serve>) =>
  fetch.mock.calls.map(([r]) => new URL(r.url).searchParams.get('cursor'))
const images = () => screen.getAllByTestId('share-item').map((li) => li.querySelector('img')!)
function show() {
  void i18n.changeLanguage('ko')
  render(
    <I18nextProvider i18n={i18n}>
      <SharePage token="tok" />
    </I18nextProvider>,
  )
}

describe('공유 화면', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })
  const open = (status: number, body: unknown) => {
    const fetch = vi.fn(async (_request: Request) =>
      Promise.resolve(
        new Response(JSON.stringify(body), {
          status,
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    )
    vi.stubGlobal('fetch', fetch)
    void i18n.changeLanguage('ko')
    render(
      <I18nextProvider i18n={i18n}>
        <SharePage token="tok" />
      </I18nextProvider>,
    )
    return fetch
  }

  it('주소의 토큰을 읽는다', () => {
    expect(shareToken('/s/abc')).toBe('abc')
    expect(shareToken('/s/')).toBe('')
  })

  it('쿠키와 인증 헤더 없이 읽어 제목과 사진을 보인다', async () => {
    const item = { id: 'm1', kind: 'photo', thumb_url: 'http://r2.test/1', view_url: '' }
    const fetch = open(200, { title: '겨울 여행', kind: 'trip', items: [item], days: [] })
    expect(await screen.findByRole('heading', { name: '겨울 여행' })).toBeInTheDocument()
    expect(screen.getAllByTestId('share-item')).toHaveLength(1)
    const [request] = fetch.mock.calls[0]
    expect(new URL(request.url).pathname).toBe('/api/v1/public/shares/tok')
    expect(request.credentials).toBe('omit')
    expect(request.headers.get('Authorization')).toBeNull()
  })

  it.each([
    [404, ko.ended],
    [500, ko.failed],
    [429, ko.busy],
  ])('%i이면 안내를 보인다', async (status, text) => {
    open(status, { error: { code: 'NOT_FOUND', message: 'x' } })
    expect(await screen.findByRole('alert')).toHaveTextContent(text)
  })

  it('다시 시도하면 이어서 읽는다', async () => {
    const pages = serve([
      () => reply(429, {}),
      () => reply(200, { ...share, items: [photo('a')], nextCursor: null }),
    ])
    show()
    fireEvent.click(await screen.findByRole('button', { name: ko.retry }))
    expect(await screen.findAllByTestId('share-item')).toHaveLength(1)
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(pages).toHaveBeenCalledTimes(2)
  })

  it('빈 쪽이 와도 다음 커서가 있으면 이어서 읽는다', async () => {
    const fetch = serve([
      () => reply(200, { ...share, items: [], nextCursor: 'c1' }),
      () => reply(200, { ...share, title: 'x', items: [], nextCursor: 'c2' }),
      () => reply(200, { ...share, items: [photo('a')], nextCursor: null }),
    ])
    show()
    expect(await screen.findAllByTestId('share-item')).toHaveLength(1)
    expect(cursors(fetch)).toEqual([null, 'c1', 'c2'])
    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('겨울 여행')
    expect(screen.queryByText(ko.empty)).not.toBeInTheDocument()
  })

  it('모든 쪽이 비었으면 사진이 없다고 알린다', async () => {
    serve([
      () => reply(200, { ...share, items: [], nextCursor: 'c1' }),
      () => reply(200, { ...share, items: [], nextCursor: null }),
    ])
    show()
    expect(await screen.findByText(ko.empty)).toBeInTheDocument()
  })

  it('이미지 오류가 나면 그 쪽만 한 번 다시 읽어 주소를 바꾼다', async () => {
    const fetch = serve([
      () => reply(200, { ...share, items: [photo('a', 1), photo('b', 1)], nextCursor: 'c1' }),
      () => reply(200, { ...share, items: [photo('c', 1)], nextCursor: null }),
      () => reply(200, { ...share, items: [photo('c', 2)], nextCursor: null }),
    ])
    show()
    fireEvent.click(await screen.findByRole('button', { name: ko.more }))
    await waitFor(() => expect(images()).toHaveLength(3))
    fireEvent.error(images()[2])
    fireEvent.error(images()[2])
    await waitFor(() => expect(images()[2]).toHaveAttribute('src', 'http://r2.test/c?v=2'))
    expect(images()[0]).toHaveAttribute('src', 'http://r2.test/a?v=1')
    await act(async () => void fireEvent.error(images()[2]))
    expect(cursors(fetch)).toEqual([null, 'c1', 'c1'])
  })

  it('다시 읽었을 때 404이면 사진을 지우고 끝난 링크라고 알린다', async () => {
    serve([
      () => reply(200, { ...share, items: [photo('a')], nextCursor: null }),
      () => reply(404, {}),
    ])
    show()
    await screen.findByTestId('share-item')
    fireEvent.error(images()[0])
    expect(await screen.findByRole('alert')).toHaveTextContent(ko.ended)
    expect(screen.queryByTestId('share-item')).not.toBeInTheDocument()
    expect(screen.queryByText('겨울 여행')).not.toBeInTheDocument()
  })

  it('크게 보기에서 넘기고, 허용한 사진에만 원본 버튼을 보인다', async () => {
    const original = { ...photo('b'), original_url: 'http://r2.test/b.jpg' }
    serve([() => reply(200, { ...share, items: [photo('a'), original], nextCursor: null })])
    show()
    fireEvent.click((await screen.findAllByRole('button', { name: /사진 열기/ }))[0])
    expect(screen.getByTestId('share-image')).toHaveAttribute('src', 'http://r2.test/a/view?v=1')
    expect(screen.queryByTestId('share-download')).not.toBeInTheDocument()
    fireEvent.keyDown(document, { key: 'ArrowRight' })
    expect(screen.getByTestId('share-position')).toHaveTextContent('2 / 2')
    expect(screen.getByTestId('share-download')).toHaveAttribute('href', 'http://r2.test/b.jpg')
    fireEvent.click(screen.getByTestId('share-close'))
    expect(screen.queryByTestId('share-viewer')).not.toBeInTheDocument()
  })

  it('주소가 만료된 뒤 원본을 누르면 새 주소를 받은 뒤 이동한다', async () => {
    const item = (v: number) => ({ ...photo('a', v), original_url: `http://r2.test/a.jpg?v=${v}` })
    const fetch = serve([
      () => reply(200, { ...share, items: [item(1)], nextCursor: null }),
      () => reply(200, { ...share, items: [item(2)], nextCursor: null }),
    ])
    show()
    fireEvent.click(await screen.findByRole('button', { name: /사진 열기/ }))
    // jsdom은 이동을 지원하지 않으므로 기본 동작을 막았는지와 바뀐 주소로 확인한다
    vi.spyOn(Date, 'now').mockReturnValue(Date.now() + 15 * 60_000)
    expect(fireEvent.click(screen.getByTestId('share-download'))).toBe(false)
    await waitFor(() =>
      expect(screen.getByTestId('share-download')).toHaveAttribute(
        'href',
        'http://r2.test/a.jpg?v=2',
      ),
    )
    expect(fetch).toHaveBeenCalledTimes(2)
  })

  it('언어를 바꾸면 문구와 문서의 언어가 바뀐다', async () => {
    serve([() => reply(404, {})])
    show()
    await screen.findByText(ko.ended)
    fireEvent.click(screen.getByTestId('share-lang-ja'))
    expect(await screen.findByText(ja.ended)).toBeInTheDocument()
    expect(document.documentElement.lang).toBe('ja')
    expect(document.body.textContent).not.toMatch(/[\u1100-\u11ff\u3130-\u318f\uac00-\ud7af]/)
  })
})

describe('날짜별 묶음', () => {
  const on = (id: string, taken_on: string | null) => ({ ...photo(id), taken_on })
  const day = (date: string, ...cards: string[]): PublicShareDay => ({ date, title: null, cards })
  const brief = (...args: Parameters<typeof shareSections>) =>
    shareSections(...args).map((s) => [s.date, s.cards, s.items.map((x) => x.item.id)])
  const days = [
    day('2026-12-02', '나'),
    day('2026-12-01', '가'),
    day('2026-12-03'),
    day('2026-12-04', '라'),
  ]

  it('사진의 순서를 지키고 카드를 그 날짜에 넣는다', () => {
    const items = [on('a', '2026-12-02'), on('b', '2026-12-02'), on('c', null)]
    expect(brief(items, days, false)).toEqual([
      ['2026-12-01', ['가'], []],
      ['2026-12-02', ['나'], ['a', 'b']],
      [null, [], ['c']],
      ['2026-12-04', ['라'], []],
    ])
    expect(shareSections(items, days, false)[1].items.map((x) => x.index)).toEqual([0, 1])
  })

  it('받지 않은 쪽이 남았으면 뒤 날짜의 카드를 아직 넣지 않는다', () => {
    expect(brief([on('a', '2026-12-02')], days, true)).toEqual([
      ['2026-12-01', ['가'], []],
      ['2026-12-02', ['나'], ['a']],
    ])
  })

  it('앨범에서 날짜가 뒤섞여도 고른 순서를 지킨다', () => {
    const items = [on('a', '2026-12-02'), on('b', '2026-12-01'), on('c', '2026-12-02')]
    expect(brief(items, [], false).map((s) => s[2])).toEqual([['a'], ['b'], ['c']])
  })
})
