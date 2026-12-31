import { Component, Suspense, type ReactNode } from 'react'
import { useLocation } from 'react-router'
import { useTranslation } from 'react-i18next'
import { ErrorNotice, Skeleton } from '@/components/ui'

/** 화면 파일을 받는 동안 보이는 빈 칸 */
export function PageSkeleton() {
  const { t } = useTranslation()
  return (
    <div
      role="status"
      aria-busy
      data-testid="page-skeleton"
      className="mx-auto flex max-w-page flex-col gap-6 px-4 py-6 lg:px-8"
    >
      <span className="sr-only">{t('common.loading')}</span>
      <Skeleton className="h-9 w-40" />
      <Skeleton className="h-40" />
      <Skeleton className="h-40" />
    </div>
  )
}

function LoadFailed() {
  const { t } = useTranslation()
  return (
    <div className="mx-auto max-w-page px-4 py-12 lg:px-8" data-testid="page-failed">
      <ErrorNotice
        text={t('common.loadFailed')}
        onRetry={() => window.location.reload()}
        retryLabel={t('common.reload')}
      />
    </div>
  )
}

interface BoundaryProps {
  pathname: string
  children: ReactNode
}

class Boundary extends Component<BoundaryProps, { failed: boolean }> {
  state = { failed: false }
  static getDerivedStateFromError() {
    return { failed: true }
  }
  componentDidUpdate(prev: BoundaryProps) {
    // key로 지우면 여행 안에서 메뉴를 옮길 때마다 실시간 연결이 끊기므로 실패했을 때만 되돌린다
    if (this.state.failed && prev.pathname !== this.props.pathname) this.setState({ failed: false })
  }
  render() {
    return this.state.failed ? <LoadFailed /> : this.props.children
  }
}

/** 화면 하나의 테두리. 한 화면이 실패해도 메뉴는 남고, 다른 주소로 가면 다시 그린다 */
export function PageFrame({ children }: { children: ReactNode }) {
  const { pathname } = useLocation()
  return (
    <Boundary pathname={pathname}>
      <Suspense fallback={<PageSkeleton />}>{children}</Suspense>
    </Boundary>
  )
}
