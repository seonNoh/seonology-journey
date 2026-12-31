import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { detectLang, i18nReady, LOCALE_LOAD_FAILED } from './app/i18n'
import './index.css'
import './app/theme'
import { App } from './App'

const root = document.getElementById('root')!

i18nReady.then(
  () =>
    createRoot(root).render(
      <StrictMode>
        <App />
      </StrictMode>,
    ),
  () => {
    const { text, reload } = LOCALE_LOAD_FAILED[detectLang()]
    createRoot(root).render(
      <main role="alert" className="flex min-h-dvh flex-col items-center justify-center gap-4 p-4">
        <p className="text-body">{text}</p>
        <button
          type="button"
          onClick={() => window.location.reload()}
          className="min-h-12 rounded-button bg-brand px-4 font-semibold text-brand-on"
        >
          {reload}
        </button>
      </main>,
    )
  },
)
