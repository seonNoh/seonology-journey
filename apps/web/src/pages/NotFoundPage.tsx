import { useNavigate } from 'react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui'

export function NotFoundPage() {
  const { t } = useTranslation()
  const nav = useNavigate()
  return (
    <div className="mx-auto max-w-page px-4 py-12 lg:px-8" data-testid="not-found">
      <h1 className="mb-4 text-title-lg">{t('common.notFound')}</h1>
      <Button variant="outline" onClick={() => nav('/', { replace: true })}>
        {t('nav.today')}
      </Button>
    </div>
  )
}
