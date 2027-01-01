import { useRef, useState, type DragEvent, type ReactNode } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Icon } from '@/components/Icon'
import { Sheet } from '@/components/Sheet'
import { useToast } from '@/components/Toast'
import { Button, Pill } from '@/components/ui'
import { groupFiles, MAX_IMAGES, pickFiles, RECEIPT_ACCEPT, type Picked } from './files'
import { uploadReceipts } from './uploads'

const hasFiles = (e: DragEvent) => Array.from(e.dataTransfer.types).includes('Files')

/**
 * 화면 전체에 파일을 끌어 놓거나 파일을 골라 영수증을 등록한다.
 * 올리기 전에 묶는 방식과 공개 범위를 정한다. 개인 영수증이 잠깐이라도 상대에게 보이지 않게 한다.
 */
export function ReceiptDrop({ children }: { children: (openPicker: () => void) => ReactNode }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const { notify } = useToast()
  const input = useRef<HTMLInputElement>(null)
  /** 안쪽 요소로 옮길 때도 dragleave가 오므로 들어온 횟수를 센다 */
  const depth = useRef(0)
  const [over, setOver] = useState(false)
  const [picked, setPicked] = useState<Picked | null>(null)
  const [together, setTogether] = useState(false)
  const [mine, setMine] = useState(false)

  const choose = (files: FileList | null) => {
    if (!files || files.length === 0) return
    const next = pickFiles(files)
    if (next.rejected.length > 0)
      notify(t('receipt.add.rejected', { names: next.rejected.join(', ') }), 'error')
    if (next.images.length > MAX_IMAGES)
      return notify(t('receipt.add.tooMany', { count: MAX_IMAGES }), 'error')
    if (next.images.length + next.pdfs.length === 0) return
    setTogether(false)
    setMine(false)
    setPicked(next)
  }

  const submit = () => {
    if (!picked) return
    const groups = groupFiles(picked, together)
    setPicked(null)
    void uploadReceipts(qc, groups, mine ? 'private' : 'shared')
  }

  const files = picked ? [...picked.images, ...picked.pdfs] : []
  return (
    <div
      data-testid="receipt-drop"
      onDragEnter={(e) => {
        if (!hasFiles(e)) return
        e.preventDefault()
        depth.current++
        setOver(true)
      }}
      onDragOver={(e) => hasFiles(e) && e.preventDefault()}
      onDragLeave={(e) => {
        if (hasFiles(e) && --depth.current <= 0) setOver(false)
      }}
      onDrop={(e) => {
        if (!hasFiles(e)) return
        e.preventDefault()
        depth.current = 0
        setOver(false)
        choose(e.dataTransfer.files)
      }}
    >
      {children(() => input.current?.click())}
      <input
        ref={input}
        type="file"
        multiple
        accept={RECEIPT_ACCEPT}
        className="hidden"
        data-testid="receipt-files"
        onChange={(e) => {
          choose(e.target.files)
          e.target.value = ''
        }}
      />
      {over ? (
        <div
          aria-hidden
          data-testid="receipt-drop-overlay"
          className="pointer-events-none fixed inset-0 z-[9998] flex items-center justify-center bg-scrim/40 p-6"
        >
          <p className="elevation-float flex items-center gap-3 rounded-card bg-bg-raised p-6 text-title">
            <Icon name="cloud-upload" size={24} />
            {t('receipt.add.dropHere')}
          </p>
        </div>
      ) : null}
      <Sheet
        open={picked !== null}
        title={t('receipt.add.title')}
        onClose={() => setPicked(null)}
        footer={
          <Button variant="primary" block onClick={submit} data-testid="receipt-upload">
            {t('receipt.add.submit')}
          </Button>
        }
      >
        <div className="flex flex-col gap-6">
          <ul className="flex flex-col gap-1" data-testid="receipt-picked">
            {files.map((f, i) => (
              <li key={`${i}-${f.name}`} className="flex min-w-0 items-center gap-2 text-body">
                <Icon name={picked?.pdfs.includes(f) ? 'file-text' : 'image'} size={20} />
                <span className="min-w-0 truncate">{f.name}</span>
              </li>
            ))}
          </ul>
          {(picked?.images.length ?? 0) > 1 ? (
            <fieldset className="flex flex-col gap-2">
              <legend className="mb-2 text-sub font-medium text-text-sub">
                {t('receipt.add.grouping')}
              </legend>
              <div className="flex flex-wrap gap-2">
                <Pill active={!together} onClick={() => setTogether(false)}>
                  {t('receipt.add.separate')}
                </Pill>
                <Pill
                  active={together}
                  onClick={() => setTogether(true)}
                  data-testid="receipt-together"
                >
                  {t('receipt.add.together')}
                </Pill>
              </div>
            </fieldset>
          ) : null}
          <fieldset className="flex flex-col gap-2">
            <legend className="mb-2 text-sub font-medium text-text-sub">
              {t('receipt.visibility')}
            </legend>
            <div className="flex flex-wrap gap-2">
              <Pill active={!mine} onClick={() => setMine(false)}>
                {t('receipt.visibleBoth')}
              </Pill>
              <Pill active={mine} onClick={() => setMine(true)} data-testid="receipt-private">
                {t('receipt.visibleMe')}
              </Pill>
            </div>
          </fieldset>
        </div>
      </Sheet>
    </div>
  )
}

/** 확인할 것이 없을 때의 큰 등록 칸 */
export function ReceiptDropZone({ onPick, title }: { onPick: () => void; title: string }) {
  const { t } = useTranslation()
  return (
    <div
      data-testid="receipt-zone"
      className="flex flex-col items-center gap-4 rounded-card border border-dashed border-line-strong px-4 py-12 text-center"
    >
      <span className="text-icon-soft">
        <Icon name="receipt" size={24} />
      </span>
      <div className="flex flex-col gap-1">
        <p className="text-title">{title}</p>
        <p className="text-body text-muted">{t('receipt.add.zoneBody', { count: MAX_IMAGES })}</p>
      </div>
      <Button variant="primary" onClick={onPick} data-testid="receipt-pick">
        {t('receipt.add.pick')}
      </Button>
    </div>
  )
}
