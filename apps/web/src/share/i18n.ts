import { createInstance } from 'i18next'
import { initReactI18next } from 'react-i18next'
import { ja, ko } from './locale'

/** 로그인하지 않는 화면이라 저장한 언어를 읽지 않고 브라우저의 언어를 따른다. 화면에서 고른 언어도 저장하지 않는다 */
const lng = navigator.language.toLowerCase().startsWith('ja') ? 'ja' : 'ko'

/** 문구가 적어 두 언어를 함께 넣는다. 본 앱의 `app/i18n.ts`와 섞이지 않도록 따로 만든다 */
export const i18n = createInstance()
// 글꼴과 화면 읽기가 언어를 따르도록 처음과 바꿀 때마다 적는다
i18n.on('languageChanged', (l) => (document.documentElement.lang = l))
void i18n.use(initReactI18next).init({
  lng,
  resources: { ko: { translation: ko }, ja: { translation: ja } },
  fallbackLng: false,
  interpolation: { escapeValue: false },
  returnNull: false,
})
