import i18n from 'i18next'
import { initReactI18next } from 'react-i18next'
import { ko } from './locales/ko'
import { ja } from './locales/ja'

export const LANG_KEY = 'journey:lang'
export type Lang = 'ko' | 'ja'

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

export function setLang(lang: Lang) {
  try {
    localStorage.setItem(LANG_KEY, lang)
  } catch {
    /* 무시 */
  }
  void i18n.changeLanguage(lang)
  document.documentElement.lang = lang
}

void i18n.use(initReactI18next).init({
  resources: { ko: { translation: ko }, ja: { translation: ja } },
  lng: detectLang(),
  fallbackLng: 'ko',
  interpolation: { escapeValue: false },
  returnNull: false,
})

if (typeof document !== 'undefined') document.documentElement.lang = detectLang()

export default i18n
