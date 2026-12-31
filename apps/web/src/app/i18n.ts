import i18n, { type BackendModule, type ResourceKey } from 'i18next'
import { initReactI18next } from 'react-i18next'

export const LANG_KEY = 'journey:lang'
export type Lang = 'ko' | 'ja'

/** 첫 화면의 문구. `t()`가 먼저 찾는다 */
const FIRST = 'translation'
/** 나머지 화면의 문구. FIRST에 없는 키를 여기에서 찾는다 */
const REST = 'rest'

/** 쓰는 언어의 문구만 내려받는다. 정적으로 가져오면 두 언어가 모두 첫 화면에 들어간다 */
const LOADERS: Record<Lang, Record<string, () => Promise<ResourceKey>>> = {
  ko: {
    [FIRST]: () => import('./locales/ko/first').then((m) => m.first),
    [REST]: () => import('./locales/ko/rest').then((m) => m.rest),
  },
  ja: {
    [FIRST]: () => import('./locales/ja/first').then((m) => m.first),
    [REST]: () => import('./locales/ja/rest').then((m) => m.rest),
  },
}

/** 문구 파일을 받지 못했을 때 쓰는 문장. 이때는 문구 파일을 쓸 수 없다 */
export const LOCALE_LOAD_FAILED: Record<Lang, { text: string; reload: string }> = {
  ko: { text: '화면을 불러오지 못했습니다.', reload: '새로 고침' },
  ja: { text: '画面を読み込めませんでした。', reload: '再読み込み' },
}

let firstLoaded: () => void
let firstFailed: (e: Error) => void
/** 첫 화면을 그리기 전에 기다린다. 문구를 받지 못하면 거부된다 */
export const i18nReady = new Promise<void>((resolve, reject) => {
  firstLoaded = resolve
  firstFailed = reject
})

const lazyLocales: BackendModule = {
  type: 'backend',
  init: () => {},
  read: (lang, ns, done) => {
    LOADERS[lang === 'ja' ? 'ja' : 'ko'][ns]().then(
      (resource) => {
        done(null, resource)
        if (ns === FIRST) firstLoaded()
      },
      (e: unknown) => {
        const error = e instanceof Error ? e : new Error(String(e))
        done(error, null)
        if (ns === FIRST) firstFailed(error)
      },
    )
  },
}

export function detectLang(): Lang {
  try {
    const saved = localStorage.getItem(LANG_KEY)
    if (saved === 'ko' || saved === 'ja') return saved
  } catch {
    /* 저장소 없이도 동작 */
  }
  return typeof navigator !== 'undefined' && navigator.language.toLowerCase().startsWith('ja')
    ? 'ja'
    : 'ko'
}

const hasLocale = (lang: Lang) =>
  i18n.hasResourceBundle(lang, FIRST) && i18n.hasResourceBundle(lang, REST)

/** 문구를 받은 뒤 언어를 바꾼다. 받지 못하면 지금 언어를 유지하고 오류를 던진다 */
export async function setLang(lang: Lang): Promise<void> {
  if (!hasLocale(lang)) {
    await i18n.reloadResources([lang])
    if (!hasLocale(lang)) throw new Error('locale not loaded')
  }
  await i18n.changeLanguage(lang)
  try {
    localStorage.setItem(LANG_KEY, lang)
  } catch {
    /* 저장하지 못해도 이번 화면에는 적용된다 */
  }
}

i18n.on('languageChanged', (lang) => {
  if (typeof document !== 'undefined') document.documentElement.lang = lang
})

/** 첫 화면 밖의 화면을 그리기 전에 기다린다. 모든 문구를 받으면 끝난다 */
export const i18nComplete: Promise<void> = i18n
  .use(lazyLocales)
  .use(initReactI18next)
  .init({
    lng: detectLang(),
    ns: [FIRST, REST],
    defaultNS: FIRST,
    fallbackNS: REST,
    // 두 언어의 키가 같으므로 다른 언어로 대신하지 않는다
    fallbackLng: false,
    interpolation: { escapeValue: false },
    returnNull: false,
    react: { useSuspense: false },
  })
  .then(() => {
    if (!hasLocale(i18n.language as Lang)) throw new Error('locale not loaded')
  })
// 기다리는 화면이 없을 때 실패해도 처리되지 않은 거부로 남기지 않는다. 기다리는 쪽은 그대로 오류를 받는다
i18nComplete.catch(() => {})

export default i18n
