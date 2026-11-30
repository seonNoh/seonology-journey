import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import './app/i18n'
import './index.css'
import './app/theme'
import { App } from './App'

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <App />
  </StrictMode>,
)
