import en from './en'

// UI language (phase 3 multilingual UI). Turkish text is the key: t('Kaydet') returns the
// English entry when the language is English, else the key itself, so a
// missing entry shows Turkish rather than nothing. `npm run i18n` lists keys
// without an English entry. Placeholders: t('{n} iş', { n: 3 }).

export type Lang = 'tr' | 'en'

const KEY = 'hpm_lang'

function initial(): Lang {
  try {
    const s = localStorage.getItem(KEY)
    if (s === 'tr' || s === 'en') return s
  } catch {
    // storage blocked: fall through to the browser language
  }
  return typeof navigator !== 'undefined' && !navigator.language.toLowerCase().startsWith('tr') ? 'en' : 'tr'
}

export const lang: Lang = initial()

// locale is for number and date formatting (toLocaleString).
export const locale = lang === 'en' ? 'en-GB' : 'tr-TR'

if (typeof document !== 'undefined') document.documentElement.lang = lang

const dict: Record<string, string> = lang === 'en' ? en : {}

export function t(key: string, vars?: Record<string, string | number | null | undefined>): string {
  let s = dict[key] ?? key
  if (vars) s = s.replace(/\{(\w+)\}/g, (m, k: string) => (k in vars ? String(vars[k] ?? '') : m))
  return s
}

// setLang stores the choice and reloads, so module-level labels follow.
export function setLang(l: Lang) {
  if (l === lang) return
  try {
    localStorage.setItem(KEY, l)
  } catch {
    return
  }
  window.location.reload()
}

// pct writes a percentage the local way: "%40" in Turkish, "40%" in English.
export function pct(v: number | string): string {
  return lang === 'en' ? `${v}%` : `%${v}`
}

// Board columns the server creates by default carry Turkish names; show the
// English ones when the language is English. Renamed columns stay as typed.
const DEFAULT_COLUMNS: Record<string, string> = { 'Yapılacak': 'To do', 'Devam ediyor': 'In progress', 'İncelemede': 'In review', 'Tamamlandı': 'Done' }

export function colName(name: string): string {
  return lang === 'en' ? (DEFAULT_COLUMNS[name] ?? name) : name
}

// dmy writes an ISO date (YYYY-MM-DD) as 15.01.2027 (Turkish) or 15/01/2027.
export function dmy(iso: string | null): string {
  if (!iso) return '—'
  const sep = lang === 'en' ? '/' : '.'
  return `${iso.slice(8, 10)}${sep}${iso.slice(5, 7)}${sep}${iso.slice(0, 4)}`
}

// monthName names the month of a YYYY-MM ('Aralık').
export function monthName(m: string): string {
  const d = new Date(m + '-01T00:00:00Z')
  return d.toLocaleDateString(locale, { month: 'long', timeZone: 'UTC' })
}

// Number formatting (pilot feedback): grouped thousands and the local decimal
// mark everywhere. num() shows up to `max` decimals (hours, points);
// fixed() always shows exactly `digits` decimals (money, rates).
export function num(v: number | null | undefined, max = 2): string {
  if (v === null || v === undefined || Number.isNaN(v)) return ''
  return v.toLocaleString(locale, { maximumFractionDigits: max })
}

export function fixed(v: number | null | undefined, digits = 2): string {
  if (v === null || v === undefined || Number.isNaN(v)) return ''
  return v.toLocaleString(locale, { minimumFractionDigits: digits, maximumFractionDigits: digits })
}

// Separators of the current locale, e.g. '.' and ',' in Turkish.
export const groupSep = (1000).toLocaleString(locale).replace(/\d/g, '') || ','
export const decimalSep = (1.5).toLocaleString(locale).replace(/\d/g, '') || '.'

// parseNum reads a number typed the local way ("1.234,56" in Turkish,
// "1,234.56" in English) and also the plain "1234.56" form. With both marks
// present the last one is the decimal mark; a single mark followed by one or
// two digits at the end is a decimal mark, otherwise it groups thousands.
export function parseNum(raw: string): number | null {
  const s = raw.replace(/[\s  ']/g, '')
  if (s === '') return null
  if (!/^-?[\d.,]+$/.test(s)) return Number.NaN
  const lastDot = s.lastIndexOf('.')
  const lastComma = s.lastIndexOf(',')
  let dec = -1
  if (lastDot >= 0 && lastComma >= 0) dec = Math.max(lastDot, lastComma)
  else {
    const mark = lastDot >= 0 ? '.' : lastComma >= 0 ? ',' : ''
    if (mark) {
      const at = s.lastIndexOf(mark)
      const once = s.indexOf(mark) === at
      const tail = s.length - at - 1
      // "1.234" in Turkish groups thousands; "1.5" or "1.25" is a decimal.
      if (once && (mark === decimalSep || tail <= 2)) dec = at
    }
  }
  const int = (dec >= 0 ? s.slice(0, dec) : s).replace(/[.,]/g, '')
  const frac = dec >= 0 ? s.slice(dec + 1).replace(/[.,]/g, '') : ''
  const v = Number(`${int || '0'}${frac ? '.' + frac : ''}`)
  return Number.isNaN(v) ? Number.NaN : v
}
