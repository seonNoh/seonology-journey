import { useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import { useTranslation } from 'react-i18next'
import { Play } from 'lucide-react'
import { Button, ErrorNotice, Pill } from '@/components/ui'
import { formatLongDate } from '@/lib/format'
import { shareSections } from '@/share/sections'
import { ShareViewer } from '@/share/ShareViewer'
import { ShareStore } from '@/share/store'

/** 로그인 없이 여는 공유 화면. 문구는 `share/locale.ts`에 있다 */
export function SharePage({ token }: { token: string }) {
  const { t, i18n } = useTranslation()
  const [store] = useState(() => new ShareStore(token))
  const { head, items, hasMore, loading, ended, problem } = useSyncExternalStore(
    store.subscribe,
    store.getState,
  )
  const [open, setOpen] = useState<number | null>(null)
  const end = useRef<HTMLDivElement>(null)

  useEffect(() => void store.more(), [store])
  useEffect(() => {
    document.title = head ? `${head.title} - Journey` : 'Journey'
  }, [head])

  // 끝이 가까워지면 다음 쪽을 읽는다. 새로 관찰하면 바로 한 번 알려 주므로 쪽이 짧아도 이어진다
  const waiting = !!head && hasMore && !loading && !problem
  useEffect(() => {
    if (!waiting || !end.current || !('IntersectionObserver' in window)) return
    const observer = new IntersectionObserver(
      (entries) => entries.some((e) => e.isIntersecting) && void store.more(),
      { rootMargin: '800px' },
    )
    observer.observe(end.current)
    return () => observer.disconnect()
  }, [waiting, store])
  // 크게 보기에서 마지막 사진에 가까워져도 이어 읽는다
  const nearEnd = open !== null && open >= items.length - 3
  useEffect(() => {
    if (waiting && nearEnd) void store.more()
  }, [waiting, nearEnd, store])

  const sections = useMemo(
    () => shareSections(items, head?.days ?? [], hasMore),
    [items, head, hasMore],
  )

  const languages = (
    <div role="group" aria-label={t('language')} className="flex shrink-0 gap-2">
      {(['ko', 'ja'] as const).map((l) => (
        <Pill
          key={l}
          active={i18n.language === l}
          aria-label={`${l.toUpperCase()} ${l === 'ko' ? t('korean') : t('japanese')}`}
          onClick={() => void i18n.changeLanguage(l)}
          data-testid={`share-lang-${l}`}
        >
          {l.toUpperCase()}
        </Pill>
      ))}
    </div>
  )
  const notice = problem ? (
    <ErrorNotice
      text={problem.kind === 'busy' ? t('busy') : t('failed')}
      onRetry={problem.retry}
      retryLabel={t('retry')}
    />
  ) : null

  return (
    <main
      className="mx-auto max-w-page px-4 pt-6 pb-[calc(32px+var(--safe-bottom))] lg:px-8"
      data-testid="share-page"
    >
      <header className="flex items-start justify-between gap-4">
        <h1 className="min-w-0 text-title-lg [overflow-wrap:anywhere]">
          {head ? head.title : 'Journey'}
        </h1>
        {languages}
      </header>
      {ended ? (
        <p role="alert" className="mt-8 text-body" data-testid="share-ended">
          {t('ended')}
        </p>
      ) : null}
      {sections.map((s, i) => (
        <section key={`${i}-${s.date}`} className="mt-8" data-testid="share-day">
          <h2 className="text-title">
            {s.date ? formatLongDate(s.date, i18n.language) : t('noDate')}
            {s.title ? ` ${s.title}` : ''}
          </h2>
          {s.cards.length > 0 ? (
            <ul className="mt-1 text-body text-text-sub" data-testid="share-cards">
              {s.cards.map((title, n) => (
                <li key={n} className="[overflow-wrap:anywhere]">
                  {title}
                </li>
              ))}
            </ul>
          ) : null}
          {s.items.length > 0 ? (
            <ul className="mt-3 grid grid-cols-3 gap-0.5 sm:grid-cols-4 lg:grid-cols-6">
              {s.items.map(({ item, index }) => (
                <li key={item.id} data-testid="share-item">
                  <button
                    type="button"
                    onClick={() => setOpen(index)}
                    aria-label={`${item.kind === 'video' ? t('openVideo') : t('openPhoto')} ${index + 1}`}
                    className="relative block aspect-square w-full overflow-hidden bg-bg-weak"
                  >
                    <img
                      src={item.thumb_url}
                      alt=""
                      loading="lazy"
                      onError={() => void store.refresh(item.id)}
                      className="h-full w-full object-cover"
                    />
                    {item.kind === 'video' ? (
                      <span
                        className="absolute inset-0 flex items-center justify-center"
                        aria-hidden
                      >
                        <span className="flex h-10 w-10 items-center justify-center rounded-pill bg-scrim text-on-scrim">
                          <Play size={20} strokeWidth={1.75} fill="currentColor" />
                        </span>
                      </span>
                    ) : null}
                  </button>
                </li>
              ))}
            </ul>
          ) : null}
        </section>
      ))}
      {head && !hasMore && items.length === 0 ? (
        <p className="mt-8 text-body text-muted">{t('empty')}</p>
      ) : null}
      <div ref={end} className="mt-8">
        {loading ? (
          <p role="status" className="text-sub text-muted">
            {t('loading')}
          </p>
        ) : (
          (notice ??
          (waiting ? <Button onClick={() => void store.more()}>{t('more')}</Button> : null))
        )}
      </div>
      {open !== null && !ended ? (
        <ShareViewer
          store={store}
          items={items}
          hasMore={hasMore}
          index={open}
          onIndex={setOpen}
          onClose={() => setOpen(null)}
        />
      ) : null}
    </main>
  )
}
