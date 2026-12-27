import { locale } from './i18n'

// Day arithmetic on ISO dates (YYYY-MM-DD), always in UTC so no time zone or
// daylight saving change moves a day.

const DAY = 86_400_000

const ms = (iso: string) => Date.parse(iso + 'T00:00:00Z')

export function addDays(iso: string, n: number): string {
  return new Date(ms(iso) + n * DAY).toISOString().slice(0, 10)
}

// diffDays is b - a in days.
export function diffDays(a: string, b: string): number {
  return Math.round((ms(b) - ms(a)) / DAY)
}

// addMonths returns the first day of the month n months after iso's month.
export function addMonths(iso: string, n: number): string {
  return new Date(Date.UTC(Number(iso.slice(0, 4)), Number(iso.slice(5, 7)) - 1 + n, 1)).toISOString().slice(0, 10)
}

// isoWeekday: 1 = Monday .. 7 = Sunday.
export function isoWeekday(iso: string): number {
  return new Date(ms(iso)).getUTCDay() || 7
}

export function mondayOf(iso: string): string {
  return addDays(iso, 1 - isoWeekday(iso))
}

export function daysBetween(from: string, to: string): string[] {
  return Array.from({ length: Math.max(0, diffDays(from, to) + 1) }, (_, i) => addDays(from, i))
}

// today is the user's local date.
export function today(): string {
  const d = new Date()
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

export function fmtDay(iso: string, opts: Intl.DateTimeFormatOptions): string {
  return new Date(ms(iso)).toLocaleDateString(locale, { ...opts, timeZone: 'UTC' })
}
