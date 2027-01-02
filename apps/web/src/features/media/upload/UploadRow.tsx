import type { TFunction } from 'i18next'
import { useTranslation } from 'react-i18next'
import { ApiError } from '@/api/client'
import { Progress } from '@/components/Progress'
import { Button } from '@/components/ui'
import { errorText } from '@/hooks/useErrorReporter'
import { UploadError } from './errors'
import { canStop, type UploadItem, type UploadQueue } from './queue'

/** 올리지 못한 이유 */
function failureText(t: TFunction, error: unknown): string {
  if (error instanceof UploadError) return t(`uploadQueue.reason.${error.reason}`)
  if (!(error instanceof ApiError)) return t('common.error')
  return error.code === 'NETWORK' ? t('uploadQueue.reason.network') : errorText(t, error)
}

function leftText(t: TFunction, seconds: number): string {
  if (seconds < 60) return t('uploadQueue.left.seconds', { seconds })
  const minutes = Math.ceil(seconds / 60)
  if (minutes < 60) return t('uploadQueue.left.minutes', { minutes })
  return t('uploadQueue.left.hours', { hours: Math.floor(minutes / 60), minutes: minutes % 60 })
}

function progressText(t: TFunction, { state, bytes, size, secondsLeft }: UploadItem): string {
  const percent = `${Math.floor((bytes * 100) / size)}%`
  if (state === 'put')
    return secondsLeft === undefined ? percent : `${percent} · ${leftText(t, secondsLeft)}`
  const text = t(`uploadQueue.state.${state}`)
  return state === 'hash' || state === 'paused' ? `${text} ${percent}` : text
}

/** 올리는 파일 하나. 진행률과 남은 시간, 멈춤과 취소를 보인다 */
export function UploadRow({ item, queue }: { item: UploadItem; queue: UploadQueue }) {
  const { t } = useTranslation()
  const { id, name, state } = item
  const action = (key: 'pause' | 'resume' | 'cancel') => (
    <Button
      size="sm"
      variant="ghost"
      aria-label={`${t(`uploadQueue.${key}`)}: ${name}`}
      data-testid={`upload-${key}`}
      onClick={() => queue[key](id)}
    >
      {t(`uploadQueue.${key}`)}
    </Button>
  )

  if (state === 'queued' || !(canStop(state) || state === 'confirm'))
    return (
      <li data-testid="upload-item" data-state={state} className="text-caption">
        <div className="flex items-center justify-between gap-2">
          <span className="min-w-0 flex-1 truncate">{name}</span>
          <span
            className={`shrink-0 ${
              state === 'error'
                ? 'text-error'
                : state === 'queued'
                  ? 'text-muted'
                  : 'text-success-text'
            }`}
          >
            {t(`uploadQueue.state.${state}`)}
          </span>
          {state === 'queued' ? action('cancel') : null}
        </div>
        {state === 'error' ? (
          // 좁은 화면에서는 알림(toast)이 아래의 버튼을 가리므로 여기에서만 알린다
          <p role="alert" className="text-muted">
            {failureText(t, item.error)}
          </p>
        ) : null}
      </li>
    )

  return (
    <li data-testid="upload-item" data-state={state} className="flex flex-col gap-1">
      <Progress
        value={item.bytes}
        max={item.size}
        label={name}
        valueText={progressText(t, item)}
        className="[&_span:first-child]:truncate"
      />
      <div className="flex min-h-9 justify-end gap-2">
        {canStop(state) ? (
          <>
            {action(state === 'paused' ? 'resume' : 'pause')}
            {action('cancel')}
          </>
        ) : null}
      </div>
    </li>
  )
}
