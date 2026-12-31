import type { HTMLAttributes } from 'react'

interface CardProps extends HTMLAttributes<HTMLElement> {
  as?: 'div' | 'section' | 'article' | 'li'
  /** 사진이나 목록이 가장자리까지 닿으면 끈다 */
  padded?: boolean
}

/** 둥글기 24, 안쪽 16, 테두리 1과 약한 그림자 */
export function Card({ as: Tag = 'div', padded = true, className = '', ...rest }: CardProps) {
  return (
    <Tag
      className={`elevation-card overflow-hidden rounded-card border border-line bg-bg-raised text-text ${padded ? 'p-4' : ''} ${className}`}
      {...rest}
    />
  )
}
