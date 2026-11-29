import { useMemo } from 'react'

interface IconProps {
  /** `ionicons/icons`의 내보내기 값(data URI) */
  src: string
  className?: string
  /** 윤곽선 아이콘의 선 굵기(mobilekit appHeader 아이콘은 36px) */
  strokeWidth?: number
  label?: string
}

function decode(src: string): string {
  const i = src.indexOf(',')
  return decodeURIComponent(src.slice(i + 1))
}

export function Icon({ src, className = '', strokeWidth, label }: IconProps) {
  const markup = useMemo(() => decode(src), [src])
  return (
    <span
      className={`inline-flex shrink-0 items-center justify-center ${className}`}
      style={
        strokeWidth
          ? ({ ['--ionicon-stroke-width' as string]: `${strokeWidth}px` } as React.CSSProperties)
          : undefined
      }
      role={label ? 'img' : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
      dangerouslySetInnerHTML={{ __html: markup }}
    />
  )
}
