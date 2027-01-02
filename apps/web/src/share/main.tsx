import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { I18nextProvider } from 'react-i18next'
import { SharePage } from '@/pages/SharePage'
import { shareToken } from './api'
import { i18n } from './i18n'
import '../index.css'

/** 공유 화면(`/s/{토큰}`)의 시작. 본 앱과 따로 빌드한다(vite.share.config.ts) */
createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <I18nextProvider i18n={i18n}>
      <SharePage token={shareToken(window.location.pathname)} />
    </I18nextProvider>
  </StrictMode>,
)
