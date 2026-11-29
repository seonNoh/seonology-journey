function parts(date: Date, tz: string) {
  const f = new Intl.DateTimeFormat('en-US', {
    timeZone: tz,
    hourCycle: 'h23',
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  })
  const o: Record<string, string> = {}
  for (const p of f.formatToParts(date)) o[p.type] = p.value
  return { y: +o.year, mo: +o.month, d: +o.day, h: +o.hour, mi: +o.minute, s: +o.second }
}

function tzOffsetMs(date: Date, tz: string): number {
  const p = parts(date, tz)
  const asUtc = Date.UTC(p.y, p.mo - 1, p.d, p.h, p.mi, p.s)
  return asUtc - Math.floor(date.getTime() / 1000) * 1000
}

const pad = (n: number) => String(n).padStart(2, '0')

/** ISO 시각을 지정 시간대의 `YYYY-MM-DDTHH:mm`로(datetime-local 입력용) */
export function isoToZonedLocal(iso: string | null | undefined, tz: string): string {
  if (!iso) return ''
  const p = parts(new Date(iso), tz)
  return `${p.y}-${pad(p.mo)}-${pad(p.d)}T${pad(p.h)}:${pad(p.mi)}`
}

/** 지정 시간대의 `YYYY-MM-DDTHH:mm`를 ISO(UTC) 문자열로 */
export function zonedLocalToIso(local: string, tz: string): string | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})$/.exec(local)
  if (!m) return null
  const guess = Date.UTC(+m[1], +m[2] - 1, +m[3], +m[4], +m[5])
  let ts = guess - tzOffsetMs(new Date(guess), tz)
  ts = guess - tzOffsetMs(new Date(ts), tz)
  return new Date(ts).toISOString()
}

/** `HH:mm` */
export function formatTime(iso: string | null | undefined, tz: string): string {
  if (!iso) return ''
  const p = parts(new Date(iso), tz)
  return `${pad(p.h)}:${pad(p.mi)}`
}

/** `YYYY.MM.DD` (date 문자열 `YYYY-MM-DD`) */
export function formatDateDots(date: string): string {
  return date.replaceAll('-', '.')
}

/** `2026.12.03 – 12.07` */
export function formatPeriod(start: string, end: string): string {
  const s = start.split('-')
  const e = end.split('-')
  if (start === end) return formatDateDots(start)
  const tail = s[0] === e[0] ? `${e[1]}.${e[2]}` : `${e[0]}.${e[1]}.${e[2]}`
  return `${s[0]}.${s[1]}.${s[2]} – ${tail}`
}

/** 요일 짧은 이름. date는 `YYYY-MM-DD` */
export function weekdayShort(date: string, locale: string): string {
  const [y, m, d] = date.split('-').map(Number)
  return new Intl.DateTimeFormat(locale, { weekday: 'short', timeZone: 'UTC' }).format(
    new Date(Date.UTC(y, m - 1, d)),
  )
}

/** `12.03` */
export function monthDay(date: string): string {
  const [, m, d] = date.split('-')
  return `${m}.${d}`
}

export function formatMoney(amount: number, currency: string, locale: string): string {
  try {
    return new Intl.NumberFormat(locale, {
      style: 'currency',
      currency,
      maximumFractionDigits: currency === 'JPY' || currency === 'KRW' ? 0 : 2,
    }).format(amount)
  } catch {
    return `${amount} ${currency}`
  }
}

export function formatDistance(m: number): string {
  return m >= 1000 ? `${(m / 1000).toFixed(1)}km` : `${Math.round(m)}m`
}

/** `yyyy.MM.dd HH:mm` */
export function formatDateTime(iso: string | null | undefined, tz: string): string {
  if (!iso) return ''
  const p = parts(new Date(iso), tz)
  return `${p.y}.${pad(p.mo)}.${pad(p.d)} ${pad(p.h)}:${pad(p.mi)}`
}

export function formatCountdown(ms: number): string {
  const total = Math.max(0, Math.floor(ms / 1000))
  const h = Math.floor(total / 3600)
  const m = Math.floor((total % 3600) / 60)
  const s = total % 60
  return h > 0 ? `${pad(h)}:${pad(m)}:${pad(s)}` : `${pad(m)}:${pad(s)}`
}

/** IANA 시간대 이름이 이 브라우저에서 쓸 수 있는 이름인지 */
export function isValidTimeZone(tz: string): boolean {
  try {
    new Intl.DateTimeFormat('en-US', { timeZone: tz })
    return tz.trim().length > 0
  } catch {
    return false
  }
}
