import { useTranslation } from 'react-i18next'
import type { Trip } from '@/api/types'
import { Sheet } from '@/components/Sheet'
import { Button, Field, Select } from '@/components/ui'
import { formatPeriod } from '@/lib/format'

/** 여행 밖에서 올릴 때 여행을 고르는 시트. 첫 화면을 줄이려고 UploadProvider가 열 때 받는다 */
export default function UploadTripSheet({
  open,
  onClose,
  trips,
  value,
  onChange,
  confirmLabel,
  onConfirm,
}: {
  open: boolean
  onClose: () => void
  trips: Trip[]
  value: string
  onChange: (tripId: string) => void
  confirmLabel: string
  /** 파일 선택 창은 누른 동작 안에서 바로 열어야 브라우저가 막지 않는다 */
  onConfirm: () => void
}) {
  const { t } = useTranslation()
  return (
    <Sheet
      open={open}
      onClose={onClose}
      title={t('upload.button')}
      footer={
        <>
          <span className="flex-1" />
          <Button onClick={onClose}>{t('common.cancel')}</Button>
          <Button variant="primary" data-testid="upload-choose" onClick={onConfirm}>
            {confirmLabel}
          </Button>
        </>
      }
    >
      <Field label={t('settings.trip')} htmlFor="upload-trip">
        <Select
          id="upload-trip"
          data-testid="upload-trip"
          value={value}
          onChange={(e) => onChange(e.target.value)}
        >
          {trips.map((x) => (
            <option key={x.id} value={x.id}>
              {x.title} ({formatPeriod(x.start_date, x.end_date)})
            </option>
          ))}
        </Select>
      </Field>
    </Sheet>
  )
}
