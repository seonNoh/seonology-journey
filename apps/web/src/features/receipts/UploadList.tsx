import { Link } from 'react-router'
import { useTranslation } from 'react-i18next'
import { ApiError } from '@/api/client'
import { Progress } from '@/components/Progress'
import { Button } from '@/components/ui'
import { errorText } from '@/hooks/useErrorReporter'
import { actionLink, ScanStatus, StatusCard } from './ScanStatus'
import { continueUpload, dismissUpload, retryUpload, useUploads, type UploadJob } from './uploads'

function Job({ job, onReupload }: { job: UploadJob; onReupload?: () => void }) {
  const { t } = useTranslation()
  const body = job.names.join(', ')
  const close = () => dismissUpload(job.key)

  if (job.phase === 'sent' && job.scanId)
    return (
      <ScanStatus scanId={job.scanId} names={job.names} onClose={close} onReupload={onReupload} />
    )

  if (job.phase === 'duplicate')
    return (
      <StatusCard icon="copy" title={t('receipt.duplicate.file')} body={body}>
        <div className="flex flex-wrap gap-2" data-testid="upload-duplicate">
          {job.duplicates.map((id) => (
            <Link key={id} to={`/receipts/${id}`} className={actionLink}>
              {t('receipt.duplicate.openOld')}
            </Link>
          ))}
          <Button onClick={() => void continueUpload(job.key)} data-testid="upload-anyway">
            {t('receipt.duplicate.anyway')}
          </Button>
          <Button variant="ghost" onClick={close} data-testid="upload-cancel">
            {t('common.cancel')}
          </Button>
        </div>
      </StatusCard>
    )

  if (job.phase === 'error')
    return (
      <StatusCard
        icon="triangle-alert"
        title={t('receipt.upload.failed')}
        body={`${body} · ${
          job.error === 'UNREADABLE'
            ? t('receipt.upload.unreadable')
            : errorText(t, new ApiError(0, job.error ?? 'INTERNAL', ''))
        }`}
        onClose={close}
      >
        {job.error === 'UNREADABLE' ? null : (
          <div>
            <Button onClick={() => void retryUpload(job.key)} data-testid="upload-retry">
              {t('receipt.upload.again')}
            </Button>
          </div>
        )}
      </StatusCard>
    )

  const percent = job.totalBytes > 0 ? Math.floor((job.sentBytes * 100) / job.totalBytes) : 0
  return (
    <StatusCard
      icon="cloud-upload"
      title={t(job.phase === 'preparing' ? 'receipt.upload.preparing' : 'receipt.scan.uploading')}
      body={body}
    >
      <Progress
        value={job.sentBytes}
        max={job.totalBytes}
        label={t('receipt.upload.progress')}
        valueText={`${percent}%`}
      />
    </StatusCard>
  )
}

/**
 * 올리는 중이거나 읽는 중인 영수증.
 * `scanId`는 기록 버튼으로 찍어 온 영수증이다. 이 화면이 올린 것이 아니어서 목록에 없다.
 */
export function UploadList({
  scanId,
  onCloseScan,
  onReupload,
}: {
  scanId?: string
  onCloseScan?: () => void
  onReupload?: () => void
}) {
  const { t } = useTranslation()
  const jobs = useUploads()
  const extra = scanId && !jobs.some((j) => j.scanId === scanId) ? scanId : undefined
  if (jobs.length === 0 && !extra) return null
  return (
    <ul
      aria-label={t('receipt.upload.list')}
      data-testid="receipt-uploads"
      className="grid gap-3 lg:grid-cols-2"
    >
      {extra ? <ScanStatus scanId={extra} onClose={onCloseScan} onReupload={onReupload} /> : null}
      {jobs.map((j) => (
        <Job key={j.key} job={j} onReupload={onReupload} />
      ))}
    </ul>
  )
}
