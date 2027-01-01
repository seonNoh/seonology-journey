import '@testing-library/jest-dom/vitest'
import { afterEach } from 'vitest'
import { cleanup } from '@testing-library/react'
import { loadMoreIcons } from '@/components/Icon'
import { resetModalLayers } from '@/components/modalLayer'

// 화면에서는 lazyPage가 먼저 받는다
await loadMoreIcons()

afterEach(() => {
  cleanup()
  resetModalLayers()
})
