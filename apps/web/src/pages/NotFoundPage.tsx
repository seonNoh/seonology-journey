import { Link } from 'react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui'

export function NotFoundPage() {
  const { t } = useTranslation()
  return (
    <div className="mx-auto max-w-page px-4 py-12 lg:px-8">
      <h1 className="mb-4 text-card font-bold lg:text-h3">{t('common.notFound')}</h1>
      <Link to="/">
        <Button variant="outline">{t('nav.home')}</Button>
      </Link>
    </div>
  )
}
