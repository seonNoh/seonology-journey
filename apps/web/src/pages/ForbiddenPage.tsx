import { useTranslation } from 'react-i18next'
import { useAuth } from '@/app/AuthContext'
import { Button } from '@/components/ui'

/** 허용 목록에 없는 계정(서버 403) */
export function ForbiddenPage() {
  const { t } = useTranslation()
  const auth = useAuth()
  return (
    <main className="mx-auto flex min-h-dvh max-w-[440px] flex-col justify-center gap-4 px-4">
      <h1 className="text-card font-bold lg:text-h3">{t('forbidden.title')}</h1>
      <p className="text-body text-gray-80">{t('forbidden.body')}</p>
      <Button
        variant="outline"
        size="lg"
        onClick={() => void auth.logout()}
        data-testid="forbidden-logout"
      >
        {t('settings.logout')}
      </Button>
    </main>
  )
}
